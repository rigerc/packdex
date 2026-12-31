// Package jar reads hashes and mod metadata from downloaded files.
package jar

import (
	"bytes"
	"crypto/sha1" //nolint:gosec // platforms identify files by SHA-1; integrity uses SHA-512
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"os"

	"github.com/rigerc/packdex/internal/model"
)

// spoolLimit is how much filtered content HashAll keeps in memory before it
// moves to a temporary file.
const spoolLimit = 4 << 20

// HashAll reads r once and returns sha1, sha512, the CurseForge fingerprint and
// the size.
func HashAll(r io.Reader) (model.Hashes, int64, error) {
	return hashAllLimit(r, spoolLimit)
}

// hashAllLimit is HashAll with an explicit spill threshold. Production callers
// use HashAll; tests lower the threshold to exercise the disk-spool path without
// hashing a multi-megabyte fixture.
func hashAllLimit(r io.Reader, limit int) (model.Hashes, int64, error) {
	// The fingerprint is seeded with the filtered length, so the filtered bytes
	// have to be kept until the end of r.
	s := &spool{limit: limit, mem: bytes.Buffer{}, file: nil}
	defer s.remove()

	d := newDigests()
	size, err := io.Copy(io.MultiWriter(d, &filter{next: s}), r)
	if err != nil {
		return noHashes(), 0, readError("cannot read the file to hash", err)
	}
	content, length, err := s.content()
	if err != nil {
		return noHashes(), 0, readError("cannot re-read the temporary hash file", err)
	}
	m := newMurmur2(fingerprintSeed, uint32(length)) //nolint:gosec // the algorithm is defined over a 32-bit length
	if _, err := io.Copy(m, content); err != nil {
		return noHashes(), 0, readError("cannot re-read the temporary hash file", err)
	}
	return d.hashes(m.sum()), size, nil
}

// HashFile is HashAll over a file. It reads the file twice instead of spooling.
func HashFile(path string) (model.Hashes, int64, error) {
	f, err := os.Open(path) //nolint:gosec // hashing the caller's chosen file is the purpose
	if err != nil {
		return noHashes(), 0, readError("cannot open "+path, err)
	}
	defer func() { _ = f.Close() }() // read-only

	d := newDigests()
	length := &counter{n: 0}
	size, err := io.Copy(io.MultiWriter(d, &filter{next: length}), f)
	if err != nil {
		return noHashes(), 0, readError("cannot read "+path, err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return noHashes(), 0, readError("cannot rewind "+path, err)
	}
	m := newMurmur2(fingerprintSeed, uint32(length.n)) //nolint:gosec // the algorithm is defined over a 32-bit length
	again := &counter{n: 0}
	if _, err := io.Copy(&filter{next: io.MultiWriter(m, again)}, f); err != nil {
		return noHashes(), 0, readError("cannot read "+path, err)
	}
	if again.n != length.n {
		return noHashes(), 0, readError(path+" changed while it was read", errors.New("length differs"))
	}
	return d.hashes(m.sum()), size, nil
}

func noHashes() model.Hashes { return model.Hashes{SHA1: "", SHA512: "", Fingerprint: 0} }

func readError(message string, err error) error {
	return &model.Error{Code: model.CodeInternal, Message: message, Hint: "check the file and free disk space", Entries: nil, Err: err}
}

type digests struct {
	sha1   hash.Hash
	sha512 hash.Hash
}

func newDigests() *digests {
	return &digests{sha1: sha1.New(), sha512: sha512.New()} //nolint:gosec // see the import
}

// Write implements io.Writer.
func (d *digests) Write(p []byte) (int, error) {
	_, _ = d.sha1.Write(p) // hash writes never fail
	return d.sha512.Write(p)
}

func (d *digests) hashes(fingerprint uint32) model.Hashes {
	return model.Hashes{
		SHA1:        hex.EncodeToString(d.sha1.Sum(nil)),
		SHA512:      hex.EncodeToString(d.sha512.Sum(nil)),
		Fingerprint: fingerprint,
	}
}

// filter drops the whitespace bytes the fingerprint ignores (SPEC 1.3).
type filter struct {
	next io.Writer
	buf  [32 << 10]byte
}

// Write implements io.Writer.
func (f *filter) Write(p []byte) (int, error) {
	n := 0
	for i, b := range p {
		if b != 9 && b != 10 && b != 13 && b != 32 {
			f.buf[n] = b
			n++
		}
		if n == len(f.buf) || (i == len(p)-1 && n > 0) {
			if _, err := f.next.Write(f.buf[:n]); err != nil {
				return 0, err
			}
			n = 0
		}
	}
	return len(p), nil
}

type counter struct{ n int64 }

// Write implements io.Writer.
func (c *counter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return len(p), nil
}

type spool struct {
	limit int
	mem   bytes.Buffer
	file  *os.File
}

// Write implements io.Writer.
func (s *spool) Write(p []byte) (int, error) {
	if s.file == nil {
		if s.mem.Len()+len(p) <= s.limit {
			return s.mem.Write(p)
		}
		f, err := os.CreateTemp("", "packdex-hash-*")
		if err != nil {
			return 0, err
		}
		s.file = f
		if _, err := s.mem.WriteTo(f); err != nil {
			return 0, err
		}
	}
	return s.file.Write(p)
}

// content rewinds the spool and returns its bytes and length.
func (s *spool) content() (io.Reader, int64, error) {
	if s.file == nil {
		return bytes.NewReader(s.mem.Bytes()), int64(s.mem.Len()), nil
	}
	length, err := s.file.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, 0, err
	}
	if _, err := s.file.Seek(0, io.SeekStart); err != nil {
		return nil, 0, err
	}
	return s.file, length, nil
}

func (s *spool) remove() {
	if s.file != nil {
		// Best effort: the file only holds a copy of public content.
		_ = s.file.Close()
		_ = os.Remove(s.file.Name())
	}
}
