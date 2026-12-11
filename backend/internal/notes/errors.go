package notes

import (
	"errors"
	"fmt"
)

var (
	// ErrNotFound: the project or document does not exist (or is archived,
	// for document operations).
	ErrNotFound = errors.New("not found")
	// ErrNameTaken: the owner already has a project with this name.
	ErrNameTaken = errors.New("project name taken")
	// ErrNotEmpty: the project still has documents (incl. archived),
	// attachments, or files bedocu does not track.
	ErrNotEmpty = errors.New("project not empty")
	// ErrFolderTaken: the target folder of a folder rename already holds
	// documents or exists on disk.
	ErrFolderTaken = errors.New("folder name taken")
	// ErrInvalidLocation: a document location names a collection of another
	// project (or none that exists), or a folder without a collection.
	ErrInvalidLocation = errors.New("invalid document location")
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
