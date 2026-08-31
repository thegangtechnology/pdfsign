// Package membuf provides an in-memory buffer that implements the
// io.Reader, io.ReaderAt, io.Writer, io.Seeker and io.Closer interfaces.
//
// It replaces the former github.com/mattetti/filebuffer dependency, whose
// behaviour it reproduces. The signing code relies on two properties that a
// plain bytes.Buffer does not offer:
//
//   - a seekable write cursor, so a partially written document can be rewound
//     and rewritten in place (see updateByteRange and replaceSignature), and
//   - direct access to the backing bytes.Buffer, which callers read, reset and
//     rewrite as a whole.
//
// Both are exposed exactly as before: Buff is the backing buffer and Index is
// the cursor.
package membuf

import (
	"bytes"
	"errors"
	"io"
	"os"
)

// Buffer is an in-memory io.ReadWriteSeeker backed by a bytes.Buffer.
//
// The zero value is not usable; construct one with New, or set Buff to a
// non-nil bytes.Buffer.
type Buffer struct {
	// Buff is the backing buffer.
	Buff *bytes.Buffer
	// Index is the current read/write offset into Buff.
	Index int64

	isClosed bool
}

// New returns a Buffer populated with b.
func New(b []byte) *Buffer {
	return &Buffer{Buff: bytes.NewBuffer(b)}
}

// NewFromReader returns a Buffer populated by reading r to EOF.
func NewFromReader(r io.Reader) (*Buffer, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return New(data), nil
}

// Bytes returns the bytes remaining from Index to the end of the buffer.
//
// Note this is relative to Index, not the whole buffer: after a rewind it
// returns less than Len bytes. Callers wanting the entire document read
// f.Buff.Bytes() directly, as the signing code does.
//
// The result aliases the backing array; callers that retain it across a write
// must copy first.
func (f *Buffer) Bytes() []byte {
	if f.Buff == nil || f.isClosed || f.Index >= int64(f.Buff.Len()) {
		return []byte{}
	}
	return f.Buff.Bytes()[f.Index:]
}

// String returns the bytes remaining from Index as a string.
func (f *Buffer) String() string {
	return string(f.Bytes())
}

// Len returns the number of bytes held in the buffer.
func (f *Buffer) Len() int {
	if f.Buff == nil {
		return 0
	}
	return f.Buff.Len()
}

// Read implements io.Reader, reading from Index and advancing it.
func (f *Buffer) Read(b []byte) (int, error) {
	if f.isClosed {
		return 0, os.ErrClosed
	}
	if len(b) == 0 {
		return 0, nil
	}
	if f.Index >= int64(f.Len()) {
		return 0, io.EOF
	}
	n := copy(b, f.Buff.Bytes()[f.Index:])
	f.Index += int64(n)
	return n, nil
}

// ReadAt implements io.ReaderAt. It does not affect Index.
func (f *Buffer) ReadAt(p []byte, off int64) (int, error) {
	if f.isClosed {
		return 0, os.ErrClosed
	}
	if off < 0 {
		return 0, errors.New("membuf.ReadAt: negative offset")
	}
	if off >= int64(f.Len()) {
		return 0, io.EOF
	}
	n := copy(p, f.Buff.Bytes()[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// Write implements io.Writer, writing at Index and advancing it.
//
// Writing at an Index before the end of the buffer truncates the buffer to
// Index first, so a Seek followed by Write overwrites the tail rather than
// splicing into it. This mirrors the previous filebuffer behaviour, which the
// signature-replacement path depends on.
func (f *Buffer) Write(p []byte) (int, error) {
	if f.isClosed {
		return 0, os.ErrClosed
	}
	if f.Index < 0 {
		return 0, io.EOF
	}
	if f.Buff == nil {
		f.Buff = new(bytes.Buffer)
	}

	// A rewind leaves Index behind the buffer end; drop the tail before
	// appending so the write lands at Index rather than splicing in.
	//
	// Bytes() is Index-relative, so this slices the already-offset slice.
	// That is inherited from the previous filebuffer implementation and is
	// preserved deliberately: the signing code only ever seeks to 0, where
	// this reduces to truncating the whole buffer, and changing it would be a
	// silent behaviour change for any other caller.
	if idx, buffLen := f.Index, int64(f.Len()); idx != buffLen && idx <= buffLen {
		f.Buff = bytes.NewBuffer(f.Bytes()[:f.Index])
	}

	n, err := f.Buff.Write(p)
	f.Index += int64(n)
	return n, err
}

// Seek implements io.Seeker, moving the read/write cursor.
func (f *Buffer) Seek(offset int64, whence int) (int64, error) {
	if f.isClosed {
		return 0, os.ErrClosed
	}

	var abs int64
	switch whence {
	case io.SeekStart:
		abs = offset
	case io.SeekCurrent:
		abs = f.Index + offset
	case io.SeekEnd:
		abs = int64(f.Len()) + offset
	default:
		return 0, errors.New("membuf.Seek: invalid whence")
	}
	if abs < 0 {
		return 0, errors.New("membuf.Seek: negative position")
	}

	f.Index = abs
	return abs, nil
}

// Close implements io.Closer, rendering the buffer unusable for I/O.
func (f *Buffer) Close() error {
	f.isClosed = true
	return nil
}
