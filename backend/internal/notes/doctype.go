package notes

import (
	"errors"
	"fmt"
)

// DocType is the kind of a document (documents.type, migration 00017). The
// client renders each kind differently; the file on disk is plain Markdown
// either way, and versions don't record it (a restore keeps the current type).
type DocType string

// Document types. Keep in sync with the CHECK of documents.type.
const (
	DocTypeDocumentation DocType = "documentation" // the default
	DocTypeInstall       DocType = "install"
	DocTypeDiagram       DocType = "diagram"
	DocTypeTodo          DocType = "todo" // a task list (v7.0.0)
)

// ErrInvalidType: a document type that is not one of the DocType constants.
var ErrInvalidType = errors.New("invalid document type")

// ParseDocType validates s: "" is DocTypeDocumentation, an unknown value
// wraps ErrInvalidType.
func ParseDocType(s string) (DocType, error) {
	switch t := DocType(s); t {
	case "":
		return DocTypeDocumentation, nil
	case DocTypeDocumentation, DocTypeInstall, DocTypeDiagram, DocTypeTodo:
		return t, nil
	}
	return "", fmt.Errorf("%w %q: must be documentation, install, diagram or todo", ErrInvalidType, s)
}

// docTypeOr is the type to store: t if set, else def. An invalid t is an
// error (callers outside the HTTP layer may skip ParseDocType).
func docTypeOr(t, def DocType) (DocType, error) {
	if t == "" {
		return def, nil
	}
	return ParseDocType(string(t))
}
