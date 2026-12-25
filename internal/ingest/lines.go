// Package ingest turns harness transcript stores into model.Message values.
package ingest

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
)

// readBuf is the initial read buffer; bufio.Reader grows past it for long lines.
const readBuf = 64 << 10

// Line is one complete JSONL line. No is 1-based.
type Line struct {
	No   int
	Data []byte
}

// ReadLines returns the complete (newline-terminated) lines of path that start at byte offset
// and the offset just after the last complete line. A torn final line is not returned and the
// offset does not advance past it. fromLine is the 1-based number of the first line at offset.
// Only bytes from offset on are read: an unchanged file costs one seek, no full read.
func ReadLines(path string, offset int64, fromLine int) ([]Line, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, offset, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, offset, err
	}
	if offset > st.Size() {
		offset = st.Size()
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, err
	}
	br := bufio.NewReaderSize(f, readBuf)
	var out []Line
	no := fromLine
	for {
		data, err := br.ReadBytes('\n')
		if len(data) > 0 && data[len(data)-1] == '\n' {
			out = append(out, Line{No: no, Data: data[:len(data)-1]})
			no++
			offset += int64(len(data))
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break // torn final line: stop, offset stays before it
			}
			return nil, offset, err
		}
	}
	return out, offset, nil
}

// ReadFirstLine returns the first complete (newline-terminated) line of path without the
// trailing newline, or nil for an empty file or a torn first line. The line may be long.
func ReadFirstLine(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := bufio.NewReaderSize(f, readBuf).ReadBytes('\n')
	if errors.Is(err, io.EOF) {
		return nil, nil // empty file or torn first line
	}
	return bytes.TrimSuffix(data, []byte{'\n'}), err
}
