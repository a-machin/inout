package claude

import (
	"bufio"
	"errors"
	"io"
	"os"
)

// ReadLines gives each whole line of the file at path from byte from on to
// line, newline included, until it says false. end is where the next read
// starts: just after the last line given. A last line with no newline yet is
// still being written, so it's left for then. read is how many bytes were
// read. The line is only good until line returns.
func ReadLines(path string, from int64, line func([]byte) bool) (end, read int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return from, 0, err
	}
	defer f.Close()
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return from, 0, err
	}
	counted := &countingReader{r: f}
	r := bufio.NewReaderSize(counted, 64<<10)
	var long []byte // a line longer than r's buffer, put together here
	for {
		b, err := r.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			long = append(long, b...)
			continue
		}
		if errors.Is(err, io.EOF) {
			return from, counted.n, nil
		}
		if err != nil {
			return from, counted.n, err
		}
		if len(long) > 0 {
			long = append(long, b...)
			b, long = long, long[:0]
		}
		from += int64(len(b))
		if !line(b) {
			return from, counted.n, nil
		}
	}
}

// countingReader counts the bytes read through it.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n += int64(n)
	return n, err
}
