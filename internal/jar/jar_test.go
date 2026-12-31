package jar

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"testing/iotest"

	"github.com/rigerc/packdex/internal/model"
)

// SMHasher's VerificationTest (github.com/rurban/smhasher, main.cpp) registers
// 0x27864C1E for MurmurHash2 x86 32-bit.
func TestMurmur2SMHasherVerification(t *testing.T) {
	sum := func(data []byte, seed uint32) uint32 {
		m := newMurmur2(seed, uint32(len(data))) //nolint:gosec // at most 1 KiB here
		for _, b := range data {                 // one byte at a time exercises the carry
			_, _ = m.Write([]byte{b})
		}
		return m.sum()
	}
	key := make([]byte, 256)
	var all []byte
	for i := range 256 {
		key[i] = byte(i)
		all = binary.LittleEndian.AppendUint32(all, sum(key[:i], uint32(256-i)))
	}
	if got := sum(all, 0); got != 0x27864C1E {
		t.Fatalf("verification = %#x", got)
	}
}

// The first two vectors are the fixtures and expected values of
// github.com/meza/curseforge-fingerprint (src/index.test.ts).
func TestHashFingerprint(t *testing.T) {
	// Filtered form of this payload ("abc" repeated) is 120 bytes, so the limit
	// cases below cross the in-memory spool threshold and force the temp-file
	// spill+rewind path without hashing a multi-megabyte fixture.
	spill := bytes.Repeat([]byte("ab \tc\r\n"), 40)
	tests := []struct {
		name  string
		input []byte
		limit int // 0: use the production default
		want  uint32
	}{
		{name: "first", input: []byte("# This is the first test file\n"), want: 3608199863},
		{name: "second", input: []byte("# This is the second test file\n"), want: 3493718775},
		{name: "whitespace ignored", input: []byte("#This\tis the\r\nfirsttest file"), want: 3608199863},
		{name: "empty", input: nil, want: 0},
		// Filtered spill is 120 bytes: 120 fits in memory, 119 spills to a temp file.
		{name: "spool exact fit", input: spill, limit: 120},
		{name: "spills over limit", input: spill, limit: 119},
		{name: "spills with limit 1", input: spill, limit: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "f")
			if err := os.WriteFile(path, tt.input, 0o600); err != nil {
				t.Fatal(err)
			}
			hash := func(r io.Reader) (model.Hashes, int64, error) {
				if tt.limit > 0 {
					return hashAllLimit(r, tt.limit)
				}
				return HashAll(r)
			}
			fromReader, n1, err := hash(iotest.HalfReader(bytes.NewReader(tt.input)))
			if err != nil {
				t.Fatal(err)
			}
			fromFile, n2, err := HashFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if fromReader != fromFile || n1 != n2 || n1 != int64(len(tt.input)) {
				t.Fatalf("HashAll = %+v %d, HashFile = %+v %d", fromReader, n1, fromFile, n2)
			}
			if tt.want != 0 && fromReader.Fingerprint != tt.want {
				t.Fatalf("fingerprint = %d, want %d", fromReader.Fingerprint, tt.want)
			}
		})
	}
}

func TestSpoolThreshold(t *testing.T) {
	for input, spills := range map[string]bool{"abc": false, "abcd": true} {
		s := &spool{limit: 3, mem: bytes.Buffer{}, file: nil}
		t.Cleanup(s.remove)
		if _, err := s.Write([]byte(input)); err != nil {
			t.Fatal(err)
		}
		if got := s.file != nil; got != spills {
			t.Errorf("write of %d bytes: spilled = %v, want %v", len(input), got, spills)
		}
	}
}

func TestHashDigests(t *testing.T) {
	got, _, err := HashAll(bytes.NewReader([]byte("abc")))
	if err != nil {
		t.Fatal(err)
	}
	// FIPS 180 example digests for "abc".
	want := model.Hashes{
		SHA1:        "a9993e364706816aba3e25717850c26c9cd0d89d",
		SHA512:      "ddaf35a193617abacc417349ae20413112e6fa4e89a97ea20a9eeee64b55d39a2192992a274fc1a836ba3c23a3feebbd454d4423643ce80e2a9ac94fa54ca49f",
		Fingerprint: got.Fingerprint,
	}
	if got != want {
		t.Fatalf("got %+v", got)
	}
}

func TestHashErrors(t *testing.T) {
	cause := errors.New("boom")
	if _, _, err := HashAll(iotest.ErrReader(cause)); !errors.Is(err, cause) {
		t.Fatalf("HashAll error = %v", err)
	}
	if _, _, err := HashFile(filepath.Join(t.TempDir(), "missing")); model.CodeOf(err) != model.CodeInternal {
		t.Fatalf("HashFile error = %v", err)
	}
	if _, err := io.Copy(&filter{next: failWriter{}}, bytes.NewReader([]byte("x"))); err == nil {
		t.Fatal("filter swallowed a write error")
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("full") }
