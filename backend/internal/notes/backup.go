package notes

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
)

// BackupProject is a project to include in a backup.
type BackupProject struct {
	ID   int64
	Name string
	Slug string
}

// BackupStats reports what WriteBackup wrote.
type BackupStats struct {
	Documents   int
	Attachments int
	Skipped     int // files listed in the DB but missing on disk
}

// storedExts are formats that are already compressed; deflating them again
// only costs CPU.
var storedExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".avif": true,
	".zip": true, ".gz": true, ".7z": true, ".mp4": true, ".mp3": true,
}

// WriteBackup streams a zip of every active document and every attachment
// of cats to w, using the on-disk layout
// (<project>/[<collection>/[<folder>/...]]<doc>.md,
// <project>/_attachments/<stored-name>), so unzipping it into an empty
// notes directory and restarting restores it; ImportBackup reads it back.
// ManifestName, written last, keeps project and collection names and
// document titles.
// Nothing is buffered on disk.
// beforeFile (may be nil) runs before each file, e.g. to extend the
// response's write deadline. The caller has filtered cats by read access.
func (s *Service) WriteBackup(ctx context.Context, w io.Writer, cats []BackupProject, beforeFile func()) (BackupStats, error) {
	var st BackupStats
	zw := zip.NewWriter(w)
	man := backupManifest{
		Version: manifestVersion, Projects: map[string]string{},
		Collections: map[string]string{}, Documents: map[string]string{},
	}
	for _, c := range cats {
		man.Projects[c.Slug] = c.Name
		// Every collection, empty ones too: the import recreates them from
		// the manifest even when no file of the zip lies in them.
		colls, err := s.db.Read.ListProjectCollections(ctx, c.ID)
		if err != nil {
			return st, fmt.Errorf("backup: list collections: %w", err)
		}
		for _, co := range colls {
			man.Collections[c.Slug+"/"+co.Slug] = co.Name
		}
		docs, err := s.db.Read.ListBackupDocuments(ctx, c.ID)
		if err != nil {
			return st, fmt.Errorf("backup: list documents: %w", err)
		}
		for _, d := range docs {
			ok, err := s.addToZip(ctx, zw, d.Path, beforeFile)
			if err != nil {
				return st, err
			}
			if ok {
				st.Documents++
				man.Documents[d.Path] = d.Title
			} else {
				st.Skipped++
			}
		}
		names, err := s.db.Read.ListProjectAttachmentNames(ctx, c.ID)
		if err != nil {
			return st, fmt.Errorf("backup: list attachments: %w", err)
		}
		for _, n := range names {
			rel, err := AttachmentRel(c.Slug, n)
			if err != nil {
				st.Skipped++
				continue
			}
			ok, err := s.addToZip(ctx, zw, rel, beforeFile)
			if err != nil {
				return st, err
			}
			if ok {
				st.Attachments++
			} else {
				st.Skipped++
			}
		}
	}
	mw, err := zw.Create(ManifestName)
	if err != nil {
		return st, fmt.Errorf("backup: add manifest: %w", err)
	}
	if err := json.NewEncoder(mw).Encode(man); err != nil {
		return st, fmt.Errorf("backup: write manifest: %w", err)
	}
	if err := zw.Close(); err != nil {
		return st, fmt.Errorf("backup: finish zip: %w", err)
	}
	return st, nil
}

// addToZip copies the file at rel (relative to the notes root) into zw
// under the same name. A missing file returns ok=false.
func (s *Service) addToZip(ctx context.Context, zw *zip.Writer, rel string, beforeFile func()) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	f, err := s.store.Open(rel)
	if errors.Is(err, fs.ErrNotExist) {
		s.logger.WarnContext(ctx, "backup: file missing", "path", rel)
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("backup: open %s: %w", rel, err)
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return false, fmt.Errorf("backup: stat %s: %w", rel, err)
	}
	if !fi.Mode().IsRegular() {
		return false, nil
	}
	if beforeFile != nil {
		beforeFile()
	}
	method := zip.Deflate
	if storedExts[strings.ToLower(path.Ext(rel))] {
		method = zip.Store
	}
	hw, err := zw.CreateHeader(&zip.FileHeader{
		Name: rel, Method: method, Modified: fi.ModTime().UTC(),
	})
	if err != nil {
		return false, fmt.Errorf("backup: add %s: %w", rel, err)
	}
	if _, err := io.Copy(hw, f); err != nil {
		return false, fmt.Errorf("backup: write %s: %w", rel, err)
	}
	return true, nil
}
