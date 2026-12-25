package filesystem

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestParseRange(t *testing.T) {
	cases := []struct {
		header     string
		start, end int64
		ok         bool
	}{
		{"bytes=0-0", 0, 0, true},
		{"bytes=2-5", 2, 5, true},
		{"bytes=4-", 4, 9, true},
		{"bytes=4-99", 4, 9, true}, // Ends after the file, so it is cut
		{"bytes=-3", 7, 9, true},   // The last 3 bytes
		{"bytes=-99", 0, 9, true},
		{"bytes=10-", 10, 9, true}, // Starts after the file, the caller answers 416

		// Not valid, so the whole file is sent
		{"", 0, 0, false},
		{"bytes=", 0, 0, false},
		{"bytes=-", 0, 0, false},
		{"bytes=5", 0, 0, false},
		{"bytes=5-2", 0, 0, false},
		{"bytes=a-b", 0, 0, false},
		{"bytes=1-b", 0, 0, false},
		{"bytes=--3", 0, 0, false},
		{"bytes=0-1,3-4", 0, 0, false},
		{"items=0-1", 0, 0, false},
		{"bytes=99999999999999999999-", 0, 0, false},
	}

	fm := &fileManager{}
	for _, c := range cases {
		start, end, ok := fm.ParseRange(c.header, 10)
		if start != c.start || end != c.end || ok != c.ok {
			t.Errorf("%q: want %d-%d %v, got %d-%d %v", c.header, c.start, c.end, c.ok, start, end, ok)
		}
	}
}

// newTestReader stores each content as its own file and joins them, like the parts of a big upload.
func newTestReader(t *testing.T, contents ...string) *SegmentedReader {
	t.Helper()
	fm := &fileManager{workingDir: t.TempDir()}
	var segs []Segment
	var start int64
	for i, content := range contents {
		id := string(rune('a' + i))
		if err := os.WriteFile(filepath.Join(fm.workingDir, id), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		segs = append(segs, Segment{FileID: id, Size: int64(len(content)), Start: start})
		start += int64(len(content))
	}
	return fm.NewSegmentedReader(segs)
}

// Tries every possible range, so each one that starts, ends or crosses at a border is included.
func TestWriteRange(t *testing.T) {
	const whole = "abcdefgh"
	sr := newTestReader(t, "abc", "d", "efgh", "")

	for start := range len(whole) + 1 {
		for end := start; end <= len(whole); end++ {
			var got bytes.Buffer
			err := sr.WriteRange(&got, int64(start), int64(end-start))
			if err != nil || got.String() != whole[start:end] {
				t.Errorf("bytes %d to %d: want %q, got %q, %v", start, end, whole[start:end], got.String(), err)
			}
		}
	}

	for _, c := range []struct{ start, length int64 }{{-1, 2}, {0, -1}, {0, 9}, {8, 1}} {
		var got bytes.Buffer
		if err := sr.WriteRange(&got, c.start, c.length); !errors.Is(err, ErrRange) || got.Len() != 0 {
			t.Errorf("start %d, length %d: want %v and no bytes, got %v and %q", c.start, c.length, ErrRange, err, got.String())
		}
	}
}

// BeforeChunk gives slow clients more time, so it has to run again for every 4 MB.
func TestWriteRangeChunks(t *testing.T) {
	content := bytes.Repeat([]byte("0123456"), 2*chunkSize/7+1) // A bit more than 2 chunks
	sr := newTestReader(t, string(content))
	calls := 0
	sr.BeforeChunk = func() { calls++ }

	var got bytes.Buffer
	if err := sr.WriteRange(&got, 1, int64(len(content)-1)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), content[1:]) {
		t.Error("the content is not the same after splitting it into chunks")
	}
	if calls != 3 {
		t.Errorf("want 3 chunks, got %d", calls)
	}
}

// A damaged file on disk must give an error, not a download that silently misses bytes.
func TestWriteRangeTruncated(t *testing.T) {
	sr := newTestReader(t, "abc", "def")
	if err := os.WriteFile(filepath.Join(sr.fm.workingDir, "a"), []byte("ab"), 0600); err != nil {
		t.Fatal(err)
	}

	var got bytes.Buffer
	if err := sr.WriteRange(&got, 0, 6); !errors.Is(err, ErrSegmentTruncated) || got.String() != "ab" {
		t.Errorf("want %q and %v, got %q and %v", "ab", ErrSegmentTruncated, got.String(), err)
	}
}
