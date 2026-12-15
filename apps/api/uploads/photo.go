package uploads

import (
	"context"
	"errors"
	"path/filepath"

	"ambar/api/photos"
)

// photo processes photos: metadata stripped without re-encoding the picture, then WebP copies to show.
type photo struct{}

func (photo) kind() string { return "photo" }

func (photo) matches(contentType string, head []byte) bool {
	return photos.SameType(contentType, photos.Sniff(head))
}

func (photo) inspect(path, contentType string) (int, int, error) {
	width, height, err := photos.Bounds(path, contentType)

	return width, height, unreadable(err)
}

func (photo) prepare(ctx context.Context, path, contentType, dir string, width, height int) (prepared, error) {
	clean := filepath.Join(dir, "original")
	if err := photos.Strip(path, clean, contentType); err != nil {
		return prepared{}, unreadable(err)
	}

	variants, err := photos.Thumbnails(ctx, clean, contentType, dir)
	if err != nil {
		return prepared{}, unreadable(err)
	}

	// The copies are already turned the right way up; when that turned the photo, so do its dimensions.
	if large := variants[len(variants)-1]; (large.Width > large.Height) != (width > height) && width != height {
		width, height = height, width
	}

	files := []preparedFile{{Variant: "original", Path: clean, ContentType: contentType, Width: width, Height: height}}
	for _, v := range variants {
		files = append(files, preparedFile{Variant: v.Name, Path: v.Path, ContentType: photos.WebP, Width: v.Width, Height: v.Height})
	}

	return prepared{Width: width, Height: height, Files: files}, nil
}

// unreadable turns photos' refusal into processing's; any other error (a tool timing out, the disk) stays
// as it is, to be retried.
func unreadable(err error) error {
	if errors.Is(err, photos.ErrUnreadable) {
		return errUnreadable
	}

	return err
}
