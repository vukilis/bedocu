package emojis

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// Admin tools (v6.0.0): rename an emoji, import many from a zip.

// Rename gives emoji id a new name and answers it before and after. Notes
// keep their `:old:` text. Errors: ErrInvalidName, ErrNameTaken, ErrNotFound.
func (s *Service) Rename(ctx context.Context, id int64, name string) (before, after gen.CustomEmoji, err error) {
	if !ValidName(name) {
		return before, after, ErrInvalidName
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	before, err = s.db.Read.GetCustomEmoji(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return before, after, ErrNotFound
	}
	if err != nil {
		return before, after, fmt.Errorf("get emoji: %w", err)
	}
	after = before
	if before.Name == name {
		return before, after, nil
	}
	if _, err := s.db.Read.GetCustomEmojiByName(ctx, name); err == nil {
		return before, after, ErrNameTaken
	}
	n, err := s.db.Write.RenameCustomEmoji(ctx, gen.RenameCustomEmojiParams{Name: name, ID: id})
	switch {
	case db.IsUniqueViolation(err):
		return before, after, ErrNameTaken
	case err != nil:
		return before, after, fmt.Errorf("rename emoji: %w", err)
	case n == 0:
		return before, after, ErrNotFound
	}
	after.Name = name
	return before, after, nil
}

// MaxImportFiles caps the images one import takes.
const MaxImportFiles = 200

// MaxImportBytes is the largest zip an import accepts: MaxImportFiles
// images at the upload limit.
func (s *Service) MaxImportBytes() int64 { return s.maxBytes * MaxImportFiles }

// ImportSkip is an image whose name an emoji already has.
type ImportSkip struct {
	File string `json:"file"`
	Name string `json:"name"`
}

// ImportIssue is a file an import could not use.
type ImportIssue struct {
	File  string `json:"file"`
	Error string `json:"error"`
}

// ImportResult is what Import did.
type ImportResult struct {
	Created []string      `json:"created"` // names
	Skipped []ImportSkip  `json:"skipped"`
	Issues  []ImportIssue `json:"issues"`
}

var imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

// ImportName turns a file name into an emoji name: the base name without
// its extension, lowercased, every run of other characters than a-z, 0-9,
// +, - and _ turned into one "_", trimmed of "_" and cut to 32 characters.
// "" when nothing is left.
func ImportName(file string) string {
	base := path.Base(strings.ReplaceAll(file, `\`, "/"))
	base = strings.TrimSuffix(base, path.Ext(base))
	var b strings.Builder
	under := false
	for _, r := range strings.ToLower(base) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '+' || r == '-' || r == '_' {
			b.WriteRune(r)
			under = r == '_'
			continue
		}
		if !under {
			b.WriteByte('_')
			under = true
		}
	}
	name := strings.Trim(b.String(), "_")
	if len(name) > 32 {
		name = strings.TrimRight(name[:32], "_")
	}
	return name
}

// Import stages the zip in r (at most limit bytes; the caller bounds the
// body) and creates one emoji per image in it, named after the file
// (ImportName). Names already taken are skipped; files that are not usable
// images are reported. Errors are only for the zip as a whole.
func (s *Service) Import(ctx context.Context, userID int64, r io.Reader) (ImportResult, error) {
	res := ImportResult{Created: []string{}, Skipped: []ImportSkip{}, Issues: []ImportIssue{}}
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return res, err
	}
	tmp := ".tmp-import-" + hex.EncodeToString(rnd[:]) + ".zip"
	f, err := s.root.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return res, fmt.Errorf("stage emoji import: %w", err)
	}
	defer func() {
		_ = f.Close()
		_ = s.root.Remove(tmp)
	}()
	size, err := io.Copy(f, r)
	if err != nil {
		return res, err // a *http.MaxBytesError stays visible to the caller
	}
	zr, err := zip.NewReader(f, size)
	if err != nil {
		return res, ErrInvalidZip
	}
	count := 0
	for _, zf := range zr.File {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		name := zf.Name
		base := path.Base(name)
		if zf.FileInfo().IsDir() || strings.HasPrefix(base, ".") || strings.HasPrefix(name, "__MACOSX/") || strings.Contains(name, "/__MACOSX/") {
			continue
		}
		if !imageExts[strings.ToLower(path.Ext(base))] {
			res.Issues = append(res.Issues, ImportIssue{File: name, Error: "not a PNG, JPEG, GIF or WebP file"})
			continue
		}
		if count++; count > MaxImportFiles {
			res.Issues = append(res.Issues, ImportIssue{File: name, Error: "more than " + strconv.Itoa(MaxImportFiles) + " images in one import"})
			continue
		}
		if zf.UncompressedSize64 > uint64(max(s.maxBytes, 0)) {
			res.Issues = append(res.Issues, ImportIssue{File: name, Error: "larger than " + strconv.FormatInt(s.maxBytes>>10, 10) + " KB"})
			continue
		}
		em := ImportName(name)
		if !ValidName(em) {
			res.Issues = append(res.Issues, ImportIssue{File: name, Error: "the file name gives no usable emoji name"})
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			res.Issues = append(res.Issues, ImportIssue{File: name, Error: "corrupt zip entry"})
			continue
		}
		_, err = s.Create(ctx, userID, em, rc)
		_ = rc.Close()
		switch {
		case err == nil:
			res.Created = append(res.Created, em)
		case errors.Is(err, ErrNameTaken):
			res.Skipped = append(res.Skipped, ImportSkip{File: name, Name: em})
		case errors.Is(err, ErrTooLarge):
			res.Issues = append(res.Issues, ImportIssue{File: name, Error: "larger than " + strconv.FormatInt(s.maxBytes>>10, 10) + " KB"})
		case errors.Is(err, ErrType):
			res.Issues = append(res.Issues, ImportIssue{File: name, Error: "not a PNG, JPEG, GIF or WebP image"})
		case errors.Is(err, ErrInvalidImage), errors.Is(err, zip.ErrFormat), errors.Is(err, zip.ErrChecksum), errors.Is(err, zip.ErrAlgorithm):
			res.Issues = append(res.Issues, ImportIssue{File: name, Error: "the image can't be read"})
		default:
			return res, err
		}
	}
	return res, nil
}
