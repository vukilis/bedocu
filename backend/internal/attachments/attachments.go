// Package attachments stores uploaded files next to the notes, at
// notes/<category-slug>/_attachments/<uuid>-<name>, with one row per file in
// the attachments table. Documents link to them with relative Markdown links
// (see AGENTS.md), so a copied category folder still renders.
package attachments

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/notes"
)

var (
	// ErrNotFound: no such attachment (or its file is gone).
	ErrNotFound = errors.New("attachment not found")
	// ErrTooLarge: the upload exceeds Options.MaxBytes.
	ErrTooLarge = errors.New("attachment too large")
	// ErrEmpty: the upload has no content.
	ErrEmpty = errors.New("attachment is empty")
	// ErrTypeNotAllowed: the sniffed content type is not in Options.AllowedTypes.
	ErrTypeNotAllowed = errors.New("attachment type not allowed")
)

const (
	maxNameRunes = 255 // display name
	maxStemLen   = 60  // slug part of the stored name
	sniffLen     = 512 // bytes http.DetectContentType looks at
)

// Options configures a Service.
type Options struct {
	MaxBytes     int64    // config uploads.max_upload_mb
	AllowedTypes []string // config uploads.allowed_types (MIME types without parameters)
	Logger       *slog.Logger
	Now          func() time.Time
}

// Service uploads and opens attachments. Access control is the caller's job
// (rbac on the attachment's category).
type Service struct {
	db     *db.DB
	notes  *notes.Service
	opts   Options
	logger *slog.Logger
	now    func() time.Time
}

// NewService returns a Service and removes staged uploads left by a crash.
func NewService(d *db.DB, n *notes.Service, opts Options) (*Service, error) {
	s := &Service{db: d, notes: n, opts: opts, logger: opts.Logger, now: opts.Now}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	if s.now == nil {
		s.now = time.Now
	}
	if err := n.Store().CleanStagedUploads(); err != nil {
		return nil, fmt.Errorf("attachments: clean staged uploads: %w", err)
	}
	return s, nil
}

// MaxBytes is the upload size limit.
func (s *Service) MaxBytes() int64 { return s.opts.MaxBytes }

// IsImage reports whether a MIME type is served inline as an image.
func IsImage(mimeType string) bool { return strings.HasPrefix(mimeType, "image/") }

// extByType is the file extension used for well-known sniffed types, so the
// stored name never claims a different type than the content.
var extByType = map[string]string{
	"image/png":       "png",
	"image/jpeg":      "jpg",
	"image/gif":       "gif",
	"image/webp":      "webp",
	"image/bmp":       "bmp",
	"application/pdf": "pdf",
	"application/zip": "zip",
	"text/plain":      "txt",
}

// UploadInput is one file to store.
type UploadInput struct {
	CategoryID int64
	DocumentID *int64 // the document it was uploaded from, if any
	UserID     int64
	Name       string // original file name (any path part is dropped)
	Body       io.Reader
}

// Upload sniffs, size-checks and stores a file and records its row. The
// caller has checked write access to the category (and that DocumentID, if
// set, belongs to it).
func (s *Service) Upload(ctx context.Context, in UploadInput) (gen.Attachment, error) {
	head := make([]byte, sniffLen)
	n, err := io.ReadFull(in.Body, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return gen.Attachment{}, fmt.Errorf("attachments: read upload: %w", err)
	}
	head = head[:n]
	if n == 0 {
		return gen.Attachment{}, ErrEmpty
	}
	mimeType := sniff(head)
	if !slices.Contains(s.opts.AllowedTypes, mimeType) {
		return gen.Attachment{}, fmt.Errorf("%w: %s", ErrTypeNotAllowed, mimeType)
	}

	store := s.notes.Store()
	staged, size, err := store.StageUpload(io.MultiReader(bytes.NewReader(head), in.Body), s.opts.MaxBytes)
	if errors.Is(err, notes.ErrTooLarge) {
		return gen.Attachment{}, ErrTooLarge
	}
	if err != nil {
		return gen.Attachment{}, fmt.Errorf("attachments: %w", err)
	}

	name := displayName(in.Name)
	stored := newUUID() + "-" + storedSuffix(name, mimeType)
	var row gen.Attachment
	err = s.notes.CommitAttachment(ctx, in.CategoryID, staged, stored, func(gen.Category) error {
		uid := in.UserID
		var err error
		row, err = s.db.Write.CreateAttachment(ctx, gen.CreateAttachmentParams{
			CategoryID: in.CategoryID, DocumentID: in.DocumentID, StoredName: stored, Name: name,
			MimeType: mimeType, SizeBytes: size, UploadedBy: &uid, Now: s.now().UnixMilli(),
		})
		return err
	})
	if err != nil {
		if rerr := store.Remove(staged); rerr != nil {
			s.logger.ErrorContext(ctx, "attachments: remove staged upload", "path", staged, "err", rerr)
		}
		if errors.Is(err, notes.ErrNotFound) {
			return gen.Attachment{}, ErrNotFound
		}
		return gen.Attachment{}, fmt.Errorf("attachments: store: %w", err)
	}
	return row, nil
}

// Open returns an attachment's row and its open file. The caller closes the file.
func (s *Service) Open(ctx context.Context, categoryID int64, storedName string) (gen.Attachment, *os.File, error) {
	row, err := s.db.Read.GetAttachmentByName(ctx, gen.GetAttachmentByNameParams{
		CategoryID: categoryID, StoredName: storedName,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return row, nil, ErrNotFound
	}
	if err != nil {
		return row, nil, fmt.Errorf("attachments: load: %w", err)
	}
	f, err := s.notes.OpenAttachment(ctx, categoryID, storedName)
	if errors.Is(err, notes.ErrNotFound) {
		return row, nil, ErrNotFound
	}
	if err != nil {
		return row, nil, err
	}
	return row, f, nil
}

// sniff returns the content type of head without parameters.
func sniff(head []byte) string {
	t := http.DetectContentType(head)
	if mt, _, err := mime.ParseMediaType(t); err == nil {
		return mt
	}
	return t
}

// displayName cleans the original file name for display: last path element,
// no control characters, at most maxNameRunes runes, "file" if empty.
func displayName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > maxNameRunes {
		name = string([]rune(name)[:maxNameRunes])
	}
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	return name
}

// storedSuffix builds "<slug>.<ext>" from a display name: the stem is
// slugified, the extension comes from the sniffed type when known (so a PNG
// is never stored as .html), otherwise from the name.
func storedSuffix(name, mimeType string) string {
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	slug := notes.Slugify(stem, "file")
	if len(slug) > maxStemLen {
		slug = strings.TrimRight(slug[:maxStemLen], "-")
	}
	e, ok := extByType[mimeType]
	if !ok {
		e = strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				return r
			}
			return -1
		}, strings.ToLower(strings.TrimPrefix(ext, ".")))
		if len(e) > 10 {
			e = e[:10]
		}
	}
	if e == "" {
		return slug
	}
	return slug + "." + e
}

// newUUID returns a random (version 4) UUID string.
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	const hexdig = "0123456789abcdef"
	out := make([]byte, 0, 36)
	for i, c := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out = append(out, '-')
		}
		out = append(out, hexdig[c>>4], hexdig[c&0x0f])
	}
	return string(out)
}
