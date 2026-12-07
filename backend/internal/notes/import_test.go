package notes

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func testZip(t *testing.T, files ...string) *zip.Reader {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i < len(files); i += 2 {
		w, err := zw.Create(files[i])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(files[i+1]))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return zr
}

func TestImportSizeLimit(t *testing.T) {
	e := newEnv(t)
	zr := testZip(t, "c/a.md", strings.Repeat("x", 100), "c/b.md", strings.Repeat("y", 100))
	_, err := e.svc.ImportBackup(context.Background(), ImportInput{UserID: e.user, Zip: zr, Conflict: ImportSkip, MaxBytes: 150})
	var inv *InvalidError
	if !errors.As(err, &inv) {
		t.Fatalf("err = %v, want InvalidError", err)
	}
	st, err := e.svc.ImportBackup(context.Background(), ImportInput{UserID: e.user, Zip: zr, Conflict: ImportSkip, MaxBytes: 200})
	if err != nil || st.DocumentsCreated != 2 {
		t.Fatalf("exact budget: %+v, %v", st, err)
	}
}

func TestBudgetReader(t *testing.T) {
	for _, tc := range []struct {
		data  string
		limit int64
		err   error
	}{
		{"abc", 3, nil},
		{"abc", 10, nil},
		{"abcd", 3, errBudget},
	} {
		b := &budgetReader{r: strings.NewReader(tc.data), left: tc.limit}
		_, err := io.ReadAll(b)
		if !errors.Is(err, tc.err) {
			t.Errorf("%q limit %d: err %v, want %v", tc.data, tc.limit, err, tc.err)
		}
	}
}

func TestParseImportConflict(t *testing.T) {
	for in, want := range map[string]ImportConflict{"": ImportSkip, "skip": ImportSkip, "overwrite": ImportOverwrite, "copy": ImportCopy} {
		if got, err := ParseImportConflict(in); err != nil || got != want {
			t.Errorf("%q → %q, %v", in, got, err)
		}
	}
	if _, err := ParseImportConflict("merge"); err == nil {
		t.Error("merge accepted")
	}
}
