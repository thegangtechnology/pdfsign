package membuf

import (
	"bytes"
	"io"
	"os"
	"testing"
)

func newBuf() (*Buffer, *bytes.Buffer) {
	b := new(bytes.Buffer)
	return &Buffer{Buff: b}, b
}

func TestWriteAppends(t *testing.T) {
	f, b := newBuf()
	if _, err := f.Write([]byte("hello ")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if _, err := f.Write([]byte("world")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if got, want := b.String(), "hello world"; got != want {
		t.Errorf("buffer = %q, want %q", got, want)
	}
	if f.Index != 11 {
		t.Errorf("Index = %d, want 11", f.Index)
	}
}

// Writing after a rewind overwrites in place from Index; it does not splice
// and does not by itself truncate the tail. This is inherited from the
// filebuffer implementation this package replaced, and is why the signing code
// calls Buff.Reset() before rewriting (see replaceSignature): Reset makes
// Buff.Len() zero, so the whole buffer is genuinely replaced.
func TestWriteAfterRewindOverwritesInPlace(t *testing.T) {
	f, b := newBuf()
	if _, err := f.Write([]byte("0123456789")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("Seek: %v", err)
	}
	if _, err := f.Write([]byte("ABC")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if got, want := b.String(), "ABC3456789"; got != want {
		t.Errorf("buffer = %q, want %q", got, want)
	}
	if f.Index != 3 {
		t.Errorf("Index = %d, want 3", f.Index)
	}
}

// Reset before rewriting is what actually replaces the contents.
func TestResetThenWriteReplacesAll(t *testing.T) {
	f, b := newBuf()
	if _, err := f.Write([]byte("0123456789")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("Seek: %v", err)
	}
	b.Reset()
	if _, err := f.Write([]byte("ABC")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if got, want := b.String(), "ABC"; got != want {
		t.Errorf("buffer = %q, want %q", got, want)
	}
}

func TestSeekEndThenWriteAppends(t *testing.T) {
	f, b := newBuf()
	if _, err := f.Write([]byte("abc")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		t.Fatalf("Seek: %v", err)
	}
	if _, err := f.Write([]byte("def")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if got, want := b.String(), "abcdef"; got != want {
		t.Errorf("buffer = %q, want %q", got, want)
	}
}

// The sequence performed by replaceSignature: rewind, snapshot, reset the
// backing buffer, then rewrite a prefix plus new content.
func TestResetThenRewrite(t *testing.T) {
	f, b := newBuf()
	if _, err := f.Write([]byte("PDFHEADER/Contents<0000>TRAILER")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("Seek: %v", err)
	}

	original := append([]byte(nil), b.Bytes()...)
	b.Reset()

	if _, err := f.Write(original[:9]); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if _, err := f.Write([]byte("<AABB>")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if got, want := b.String(), "PDFHEADER<AABB>"; got != want {
		t.Errorf("buffer = %q, want %q", got, want)
	}
}

func TestReadAdvancesIndex(t *testing.T) {
	f, _ := newBuf()
	if _, err := f.Write([]byte("abcdefgh")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if _, err := f.Seek(2, io.SeekStart); err != nil {
		t.Fatalf("Seek: %v", err)
	}

	p := make([]byte, 3)
	n, err := f.Read(p)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got, want := string(p[:n]), "cde"; got != want {
		t.Errorf("Read = %q, want %q", got, want)
	}
	if f.Index != 5 {
		t.Errorf("Index = %d, want 5", f.Index)
	}
}

func TestReadAtEOF(t *testing.T) {
	f := New([]byte("abc"))
	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		t.Fatalf("Seek: %v", err)
	}
	if _, err := f.Read(make([]byte, 1)); err != io.EOF {
		t.Errorf("Read at end = %v, want io.EOF", err)
	}
}

func TestReadAtDoesNotMoveIndex(t *testing.T) {
	f := New([]byte("0123456789"))
	p := make([]byte, 4)
	n, err := f.ReadAt(p, 3)
	if err != nil {
		t.Fatalf("ReadAt: %v", err)
	}
	if got, want := string(p[:n]), "3456"; got != want {
		t.Errorf("ReadAt = %q, want %q", got, want)
	}
	if f.Index != 0 {
		t.Errorf("Index = %d, want 0 (ReadAt must not seek)", f.Index)
	}
}

func TestReadAtShortReadReturnsEOF(t *testing.T) {
	f := New([]byte("abc"))
	if _, err := f.ReadAt(make([]byte, 8), 1); err != io.EOF {
		t.Errorf("short ReadAt = %v, want io.EOF", err)
	}
	if _, err := f.ReadAt(make([]byte, 1), 3); err != io.EOF {
		t.Errorf("ReadAt past end = %v, want io.EOF", err)
	}
	if _, err := f.ReadAt(make([]byte, 1), -1); err == nil {
		t.Error("ReadAt with negative offset should error")
	}
}

// Bytes is deliberately Index-relative, matching the filebuffer behaviour this
// package replaced. Callers wanting the whole document use f.Buff.Bytes().
func TestBytesIsIndexRelative(t *testing.T) {
	f := New([]byte("0123456789"))
	if got, want := string(f.Bytes()), "0123456789"; got != want {
		t.Errorf("Bytes at 0 = %q, want %q", got, want)
	}
	if _, err := f.Seek(4, io.SeekStart); err != nil {
		t.Fatalf("Seek: %v", err)
	}
	if got, want := string(f.Bytes()), "456789"; got != want {
		t.Errorf("Bytes at 4 = %q, want %q", got, want)
	}
	if got, want := f.Len(), 10; got != want {
		t.Errorf("Len = %d, want %d (Len is absolute)", got, want)
	}
	if got, want := f.String(), "456789"; got != want {
		t.Errorf("String = %q, want %q", got, want)
	}
}

func TestSeekWhence(t *testing.T) {
	f := New([]byte("0123456789"))
	for _, tc := range []struct {
		name   string
		offset int64
		whence int
		want   int64
	}{
		{"start", 3, io.SeekStart, 3},
		{"current", 2, io.SeekCurrent, 5},
		{"end", -2, io.SeekEnd, 8},
		{"past end is allowed", 20, io.SeekStart, 20},
	} {
		got, err := f.Seek(tc.offset, tc.whence)
		if err != nil {
			t.Fatalf("%s: Seek: %v", tc.name, err)
		}
		if got != tc.want {
			t.Errorf("%s: Seek = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestSeekErrors(t *testing.T) {
	f := New([]byte("abc"))
	if _, err := f.Seek(0, 99); err == nil {
		t.Error("invalid whence should error")
	}
	if _, err := f.Seek(-1, io.SeekStart); err == nil {
		t.Error("negative position should error")
	}
}

func TestClosedBufferRejectsIO(t *testing.T) {
	f := New([]byte("abc"))
	if err := f.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := f.Write([]byte("x")); err != os.ErrClosed {
		t.Errorf("Write after Close = %v, want os.ErrClosed", err)
	}
	if _, err := f.Read(make([]byte, 1)); err != os.ErrClosed {
		t.Errorf("Read after Close = %v, want os.ErrClosed", err)
	}
	if _, err := f.ReadAt(make([]byte, 1), 0); err != os.ErrClosed {
		t.Errorf("ReadAt after Close = %v, want os.ErrClosed", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != os.ErrClosed {
		t.Errorf("Seek after Close = %v, want os.ErrClosed", err)
	}
	if got := f.Bytes(); len(got) != 0 {
		t.Errorf("Bytes after Close = %q, want empty", got)
	}
}

func TestNewFromReader(t *testing.T) {
	f, err := NewFromReader(bytes.NewReader([]byte("payload")))
	if err != nil {
		t.Fatalf("NewFromReader: %v", err)
	}
	if got, want := f.Buff.String(), "payload"; got != want {
		t.Errorf("buffer = %q, want %q", got, want)
	}
}

func TestZeroValueWriteAllocates(t *testing.T) {
	var f Buffer
	if _, err := f.Write([]byte("abc")); err != nil {
		t.Fatalf("Write to zero value: %v", err)
	}
	if got, want := f.Buff.String(), "abc"; got != want {
		t.Errorf("buffer = %q, want %q", got, want)
	}
}

// Buffer must satisfy the interfaces the signing code relies on.
var (
	_ io.ReadWriteSeeker = (*Buffer)(nil)
	_ io.ReaderAt        = (*Buffer)(nil)
	_ io.Closer          = (*Buffer)(nil)
)
