package photos

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// The parsers here read bytes anyone can upload, so they are fuzzed: `go test -fuzz=FuzzStripJPEG ./photos`
// (one target at a time). Plain `go test` runs every seed below and every input saved in testdata/fuzz, so
// a crash found once stays a regression test.
//
// Each target checks more than "no panic": a strip that succeeds must be idempotent. Stripping its own
// output again changes nothing, which only holds if the first pass left no metadata behind (a second pass
// would drop it) and wrote a file its own parser accepts.

// seeds adds small hand-made files of each format, then, when libvips is installed, the realistic fixtures
// with metadata that the other tests use.
func seeds(f *testing.F, kind string) {
	f.Helper()

	switch kind {
	case JPEG:
		f.Add(tinyJPEG())
	case PNG:
		f.Add(tinyPNG())
	case WebP:
		f.Add(tinyWebP())
	case HEIC:
		f.Add(tinyHEIF())
	}

	if CheckTools(context.Background()) != nil {
		return
	}

	dir := f.TempDir()

	var path string

	switch kind {
	case JPEG:
		path = jpegWithSecrets(f, dir)
	case PNG:
		path = pngWithSecrets(f, dir)
	case WebP:
		path = webpWithSecrets(f, dir)
	case HEIC:
		// Not every libvips writes HEIC; without it the hand-made seed is enough.
		path = filepath.Join(dir, "secrets.heic")
		if exec.Command("vips", "copy", jpegWithSecrets(f, dir), path).Run() != nil {
			return
		}
	}

	f.Add(mustRead(f, path))
}

func FuzzStripJPEG(f *testing.F) {
	seeds(f, JPEG)

	f.Fuzz(func(t *testing.T, data []byte) {
		var once bytes.Buffer
		if err := stripJPEG(bytes.NewReader(data), &once); err != nil {
			unreadableOnly(t, err)

			return
		}

		var twice bytes.Buffer
		if err := stripJPEG(bytes.NewReader(once.Bytes()), &twice); err != nil {
			t.Fatalf("its own output is unreadable: %v", err)
		}

		if !bytes.Equal(once.Bytes(), twice.Bytes()) {
			t.Fatal("a second strip changed the file: the first one left something behind")
		}
	})
}

func FuzzStripPNG(f *testing.F) {
	seeds(f, PNG)

	f.Fuzz(func(t *testing.T, data []byte) {
		var once bytes.Buffer
		if err := stripPNG(bytes.NewReader(data), &once); err != nil {
			unreadableOnly(t, err)

			return
		}

		var twice bytes.Buffer
		if err := stripPNG(bytes.NewReader(once.Bytes()), &twice); err != nil {
			t.Fatalf("its own output is unreadable: %v", err)
		}

		if !bytes.Equal(once.Bytes(), twice.Bytes()) {
			t.Fatal("a second strip changed the file: the first one left something behind")
		}
	})
}

func FuzzStripWebP(f *testing.F) {
	seeds(f, WebP)

	f.Fuzz(func(t *testing.T, data []byte) {
		dir := t.TempDir()
		in := write(t, dir, "in.webp", data)

		// Bounds reads the same header before processing; it must refuse, never crash.
		_, _, _ = webpBounds(in)

		once, err := stripWebPFile(in)
		if err != nil {
			unreadableOnly(t, err)

			return
		}

		twice, err := stripWebPFile(write(t, dir, "once.webp", once))
		if err != nil {
			t.Fatalf("its own output is unreadable: %v", err)
		}

		if !bytes.Equal(once, twice) {
			t.Fatal("a second strip changed the file: the first one left something behind")
		}
	})
}

func FuzzStripHEIF(f *testing.F) {
	seeds(f, HEIC)

	f.Fuzz(func(t *testing.T, data []byte) {
		dir := t.TempDir()
		path := write(t, dir, "in.heic", data)

		if err := stripHEIF(path); err != nil {
			unreadableOnly(t, err)

			return
		}

		once := mustRead(t, path)

		// Items are emptied in place: nothing may move, so the file keeps its length.
		if len(once) != len(data) {
			t.Fatalf("the file went from %d to %d bytes", len(data), len(once))
		}

		if err := stripHEIF(path); err != nil {
			t.Fatalf("its own output is unreadable: %v", err)
		}

		if !bytes.Equal(once, mustRead(t, path)) {
			t.Fatal("a second strip changed the file: the first one left something behind")
		}
	})
}

// FuzzOrientation covers the one EXIF reader: whatever the block says, the answer is a valid orientation,
// and the block written for it reads back the same.
func FuzzOrientation(f *testing.F) {
	f.Add(secretTIFF(6))
	f.Add(orientationTIFF(8))
	f.Add([]byte("MM\x00\x2a\x00\x00\x00\x08"))

	f.Fuzz(func(t *testing.T, tiff []byte) {
		o := orientation(tiff)
		if o < 1 || o > 8 {
			t.Fatalf("orientation %d", o)
		}

		if back := orientation(orientationTIFF(o)); back != o {
			t.Fatalf("wrote %d, read %d", o, back)
		}
	})
}

func FuzzSniff(f *testing.F) {
	for _, seed := range [][]byte{tinyJPEG(), tinyPNG(), tinyWebP(), tinyHEIF(), []byte("<svg>")} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, head []byte) {
		if kind := Sniff(head); kind != "" && !SameType(kind, kind) {
			t.Fatalf("%q is not the same type as itself", kind)
		}
	})
}

// The hand-made seeds are files the parsers accept, so fuzzing starts from the paths that write output,
// and their secrets are gone after one strip.
func TestTinySeedsStrip(t *testing.T) {
	dir := t.TempDir()

	var jpeg, png bytes.Buffer
	if err := stripJPEG(bytes.NewReader(tinyJPEG()), &jpeg); err != nil {
		t.Fatalf("JPEG: %v", err)
	}

	if err := stripPNG(bytes.NewReader(tinyPNG()), &png); err != nil {
		t.Fatalf("PNG: %v", err)
	}

	webp, err := stripWebPFile(write(t, dir, "tiny.webp", tinyWebP()))
	if err != nil {
		t.Fatalf("WebP: %v", err)
	}

	heif := write(t, dir, "tiny.heic", tinyHEIF())
	if err := stripHEIF(heif); err != nil {
		t.Fatalf("HEIF: %v", err)
	}

	for name, out := range map[string][]byte{JPEG: jpeg.Bytes(), PNG: png.Bytes(), WebP: webp, HEIC: mustRead(t, heif)} {
		for _, secret := range []string{"Jane Secret", "TRAILER", "creator"} {
			if name == HEIC && secret == "TRAILER" {
				continue // HEIF has no trailer to drop; the seed has none
			}

			if bytes.Contains(out, []byte(secret)) {
				t.Errorf("%s still contains %q", name, secret)
			}
		}

		if name != HEIC && orientationOf(t, name, out) != 6 {
			t.Errorf("%s lost its orientation", name)
		}
	}
}

// Locations a hostile HEIF can declare for its Exif item. Each was a way to take the API down or to write
// over the file's own structure; all must be refused at once.
func TestStripHEIFRefusesHostileLocations(t *testing.T) {
	// iloc v0 with offset, length and base sizes as given, then items of (id, extents...).
	iloc := func(sizes byte, items ...[]byte) []byte {
		p := []byte{0, 0, 0, 0, sizes, 0x00}
		p = binary.BigEndian.AppendUint16(p, uint16(len(items)))

		for _, item := range items {
			p = append(p, item...)
		}

		return p
	}

	item := func(id uint16, extents uint16, fields ...[]byte) []byte {
		b := binary.BigEndian.AppendUint16(nil, id)
		b = append(b, 0, 0) // data_reference_index
		b = binary.BigEndian.AppendUint16(b, extents)

		for _, f := range fields {
			b = append(b, f...)
		}

		return b
	}

	u64 := func(v uint64) []byte { return binary.BigEndian.AppendUint64(nil, v) }
	u32 := func(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }

	// 2 000 items of 65 535 empty extents: 12 KB that used to allocate over 10 GB.
	var many [][]byte
	for i := range 2000 {
		many = append(many, item(uint16(i+1), 0xFFFF))
	}

	cases := map[string][]byte{
		"fields of zero bytes":     iloc(0x00, many...),
		"offset plus length wraps": iloc(0x88, item(1, 1, u64(1<<62), u64(1<<62+1<<61))),
		"over the meta box":        iloc(0x44, item(1, 1, u32(3), u32(48))),
		"past the end":             iloc(0x44, item(1, 1, u32(0), u32(1<<30))),
		"overlapping extents":      iloc(0x44, item(1, 2, u32(0), u32(0), u32(0), u32(0))),
		"a length of all of it":    iloc(0x40, item(1, 1, u32(0))),
		"a 3-byte offset":          iloc(0x34, item(1, 1, []byte{0, 0, 0}, u32(4))),
	}

	for name, payload := range cases {
		t.Run(name, func(t *testing.T) {
			path := write(t, t.TempDir(), "hostile.heic", heifWithILOC(payload))
			before := mustRead(t, path)

			start := time.Now()
			if err := stripHEIF(path); !errors.Is(err, ErrUnreadable) {
				t.Fatalf("got %v, want unreadable", err)
			}

			if took := time.Since(start); took > time.Second {
				t.Errorf("took %v", took)
			}

			if !bytes.Equal(before, mustRead(t, path)) {
				t.Error("a refused file was written to")
			}
		})
	}
}

// A chunk header can claim any size; memory follows the bytes that are really there.
func TestStripPNGAllocatesWhatIsThere(t *testing.T) {
	b := []byte("\x89PNG\r\n\x1a\n")
	b = binary.BigEndian.AppendUint32(b, 1<<31-1)
	b = append(b, "eXIf"...)

	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)
	err := stripPNG(bytes.NewReader(b), io.Discard)
	runtime.ReadMemStats(&after)

	if !errors.Is(err, ErrUnreadable) {
		t.Fatalf("got %v, want unreadable", err)
	}

	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 1<<20 {
		t.Fatalf("a %d-byte file allocated %d MB", len(b), allocated>>20)
	}
}

// heifWithILOC is tinyHEIF's layout with any iloc payload; its Exif item has id 1.
func heifWithILOC(ilocPayload []byte) []byte {
	box := func(kind string, payload []byte) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(8+len(payload)))

		return append(append(b, kind...), payload...)
	}

	infe := box("infe", append([]byte{2, 0, 0, 0, 0, 1, 0, 0}, "Exif"...))
	iinf := box("iinf", append([]byte{0, 0, 0, 0, 0, 1}, infe...))
	ftyp := box("ftyp", []byte("heic\x00\x00\x00\x00mif1heic"))
	meta := box("meta", append(append([]byte{0, 0, 0, 0}, iinf...), box("iloc", ilocPayload)...))

	return append(append(ftyp, meta...), box("mdat", append([]byte{0, 0, 0, 0}, secretTIFF(6)...))...)
}

// orientationOf finds the orientation block a strip wrote back.
func orientationOf(t *testing.T, kind string, out []byte) uint16 {
	t.Helper()

	i := bytes.Index(out, orientationTIFF(6)[:8])
	if i < 0 {
		t.Fatalf("%s: no orientation block", kind)
	}

	return orientation(out[i:])
}

func unreadableOnly(t *testing.T, err error) {
	t.Helper()

	if !errors.Is(err, ErrUnreadable) {
		t.Fatalf("a bad file must be unreadable, got: %v", err)
	}
}

func write(t *testing.T, dir, name string, data []byte) string {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func stripWebPFile(path string) ([]byte, error) {
	in, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer in.Close()

	var out bytes.Buffer
	err = stripWebP(in, &out)

	return out.Bytes(), err
}

// tinyJPEG is a JPEG's structure around a fake scan: EXIF with secrets, a comment, a scan with stuffed
// bytes and a restart marker, the end, and a trailer.
func tinyJPEG() []byte {
	seg := func(marker byte, body []byte) []byte {
		s := []byte{0xFF, marker, 0, 0}
		binary.BigEndian.PutUint16(s[2:], uint16(len(body)+2))

		return append(s, body...)
	}

	b := []byte{0xFF, 0xD8}
	b = append(b, seg(0xE0, []byte("JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00"))...)
	b = append(b, app1(secretTIFF(6))...)
	b = append(b, seg(0xFE, []byte("Jane Secret"))...)
	b = append(b, seg(0xDB, make([]byte, 65))...)
	b = append(b, seg(0xDA, []byte{1, 1, 0, 0, 63, 0})...)
	b = append(b, 0x12, 0xFF, 0x00, 0x34, 0xFF, 0xD0, 0x56, 0xFF, 0xD9)

	return append(b, "TRAILER"...)
}

func tinyPNG() []byte {
	b := []byte("\x89PNG\r\n\x1a\n")
	b = append(b, chunk("IHDR", []byte{0, 0, 0, 1, 0, 0, 0, 1, 8, 2, 0, 0, 0})...)
	b = append(b, chunk("eXIf", secretTIFF(6))...)
	b = append(b, chunk("tEXt", []byte("Author\x00Jane Secret"))...)
	b = append(b, chunk("IDAT", []byte{0x78, 0x9c, 0x63, 0, 0, 0, 1, 0, 1})...)
	b = append(b, chunk("IEND", nil)...)

	return append(b, "TRAILER"...)
}

func tinyWebP() []byte {
	var body bytes.Buffer
	body.WriteString("WEBP")
	writeRIFF(&body, "VP8X", []byte{0x0C, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	writeRIFF(&body, "VP8 ", []byte{0, 0, 0, 0x9d, 0x01, 0x2a, 1, 0, 1, 0, 0})
	writeRIFF(&body, "EXIF", secretTIFF(6))
	writeRIFF(&body, "XMP ", []byte(secretXMP))

	b := []byte("RIFF")
	b = binary.LittleEndian.AppendUint32(b, uint32(body.Len()))

	return append(append(b, body.Bytes()...), "TRAILER"...)
}

// tinyHEIF is the part of a HEIF file stripping reads: ftyp, a meta box listing an Exif item (iinf) and
// where its bytes are (iloc), and the mdat holding them.
func tinyHEIF() []byte {
	box := func(kind string, payload []byte) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(8+len(payload)))

		return append(append(b, kind...), payload...)
	}

	exif := append([]byte{0, 0, 0, 0}, secretTIFF(6)...)

	infe := box("infe", append([]byte{2, 0, 0, 0, 0, 1, 0, 0}, "Exif"...))
	iinf := box("iinf", append([]byte{0, 0, 0, 0, 0, 1}, infe...))

	ftyp := box("ftyp", []byte("heic\x00\x00\x00\x00mif1heic"))

	// iloc v0: offset and length 4 bytes, no base; one item (id 1), one extent.
	iloc := func(offset uint32) []byte {
		p := []byte{0, 0, 0, 0, 0x44, 0x00, 0, 1, 0, 1, 0, 0, 0, 1}
		p = binary.BigEndian.AppendUint32(p, offset)
		p = binary.BigEndian.AppendUint32(p, uint32(len(exif)))

		return box("iloc", p)
	}

	meta := box("meta", append(append([]byte{0, 0, 0, 0}, iinf...), iloc(0)...))
	offset := uint32(len(ftyp) + len(meta) + 8)
	meta = box("meta", append(append([]byte{0, 0, 0, 0}, iinf...), iloc(offset)...))

	return append(append(ftyp, meta...), box("mdat", exif)...)
}
