package notes

import (
	"errors"
	"fmt"
)

var (
	// ErrNotFound: the category or document does not exist (or is archived,
	// for document operations).
	ErrNotFound = errors.New("not found")
	// ErrNameTaken: the owner already has a category with this name.
	ErrNameTaken = errors.New("category name taken")
	// ErrNotEmpty: the category still has documents (incl. archived),
	// attachments, or files bedocu does not track.
	ErrNotEmpty = errors.New("category not empty")
	// ErrFolderTaken: the target folder of a folder rename already holds
	// documents or exists on disk.
	ErrFolderTaken = errors.New("folder name taken")
)

// InvalidError is a validation failure; Msg is safe to show to the user.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

func invalid(format string, args ...any) error {
	return &InvalidError{Msg: fmt.Sprintf(format, args...)}
}

// ConflictError is returned by UpdateDocument when the client's version is
// stale. Current is the document as it is now.
type ConflictError struct {
	Current Document
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("version conflict: document %d is at version %d", e.Current.ID, e.Current.Version)
}
