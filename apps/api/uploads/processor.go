package uploads

import (
	"context"
	"errors"

	"ambar/api/photos"
)

// processor is what one kind of file needs from processing. Everything else (signing, the quota, leases,
// checking the bytes against what was declared, duplicates, storage, the moment's transaction) is the same
// for every kind and lives in process. Adding a kind means writing a processor and registering its
// content types in processors; nothing else changes.
type processor interface {
	// kind is the moment kind the file becomes ("photo").
	kind() string
	// matches reports whether head, the file's first 32 bytes, really is contentType.
	matches(contentType string, head []byte) bool
	// inspect reads the file's dimensions without decoding it and refuses what can't be kept (a bomb, a
	// layout it won't guess at). It runs before the duplicate check, so it must be cheap.
	inspect(path, contentType string) (width, height int, err error)
	// prepare writes the files to keep into dir: the clean original first, then the copies that are
	// shown. width and height come from inspect; the result carries the moment's final ones.
	prepare(ctx context.Context, path, contentType, dir string, width, height int) (prepared, error)
}

// prepared is what a processor made from one file, ready to store.
type prepared struct {
	Width, Height int
	Files         []preparedFile
}

type preparedFile struct {
	Variant     string
	Path        string
	ContentType string
	Width       int
	Height      int
}

// errUnreadable: the bytes aren't a file its processor can read (corrupt, truncated, a bomb). The upload
// fails with unreadable-file; retrying can't change it.
var errUnreadable = errors.New("uploads: unreadable file")

// processors are the content types Ambar keeps, each with what processes it. Create refuses any other type
// with unsupported-type. Never SVG or HTML, which could run as a page.
var processors = map[string]processor{
	photos.JPEG: photo{},
	photos.PNG:  photo{},
	photos.WebP: photo{},
	photos.HEIC: photo{},
	photos.HEIF: photo{},
}
