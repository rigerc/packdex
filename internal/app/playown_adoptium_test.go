package app

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rigerc/packdex/internal/java"
	"github.com/rigerc/packdex/internal/model"
)

// noSystemJava stands for a computer without a Java of the needed version.
func noSystemJava(context.Context, java.Query) (java.Java, []model.Warning, error) {
	return java.Java{}, nil, &model.Error{
		Code: model.CodeJavaMissing, Message: "no Java 21 was found", Hint: "java_paths", Entries: nil, Err: nil,
	}
}

func (s *playServices) sawURL(part string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.asked {
		if strings.Contains(u, part) {
			return true
		}
	}
	return false
}

func (s *playServices) setBody(url string, body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bodies[url] = body
}

func TestPlayOwnDownloadsJavaFromAdoptium(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	s.findJava = noSystemJava
	s.services.adoptium(t)
	res, err := s.play(s.request(""))
	if err != nil || !res.Started || res.Game == nil {
		t.Fatalf("%+v %v", res, err)
	}
	managed := filepath.Join(s.gameDir, "java", "temurin-21", "bin", "java")
	info, err := os.Stat(managed)
	if err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("managed Java %s: %v", managed, err)
	}
	if _, err := os.Stat(filepath.Join(s.gameDir, "java", "temurin-21", ".packdex-java.json")); err != nil {
		t.Fatalf("no ready marker: %v", err)
	}
	if !s.services.sawURL(adoptiumAPIURL) || !s.services.sawURL(adoptiumArchive) {
		t.Errorf("requests %q", s.services.asked)
	}
	if !s.said("getting Java 21 from Adoptium") {
		t.Errorf("messages %q", s.messages)
	}

	// Without any network, the second start reuses the managed Java.
	s.services.down = true
	before := s.services.requests()
	res, err = s.play(s.request(""))
	if err != nil || !res.Started {
		t.Fatalf("%+v %v", res, err)
	}
	if s.services.requests() != before {
		t.Errorf("requests %q", s.services.asked[before:])
	}
}

func TestPlayOwnAdoptiumChecksumMismatch(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	s.findJava = noSystemJava
	s.services.adoptium(t)
	s.services.mu.Lock()
	orig := s.services.bodies[adoptiumArchive]
	s.services.mu.Unlock()
	tampered := bytes.Clone(orig)
	tampered[len(tampered)-1] ^= 0xff
	s.services.setBody(adoptiumArchive, tampered)
	res, err := s.play(s.request(""))
	if model.CodeOf(err) != model.CodeIntegrity || res.Started {
		t.Fatalf("got %v (%s)", err, model.CodeOf(err))
	}
	if !strings.Contains(err.Error(), "Java 21") || !strings.Contains(err.Error(), "Adoptium") {
		t.Errorf("error %q", err.Error())
	}
	if _, err := os.Stat(filepath.Join(s.gameDir, "java", "temurin-21")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a broken Java was left behind: %v", err)
	}
}

func TestPlayOwnJavaNeedsConnection(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	s.findJava = noSystemJava
	s.services.adoptium(t)
	q := s.request("")
	q.Prepare = true
	if _, err := s.play(q); err != nil {
		t.Fatal(err)
	}
	// The game is prepared, but its Java is gone and there is no network.
	if err := os.RemoveAll(filepath.Join(s.gameDir, "java")); err != nil {
		t.Fatal(err)
	}
	s.services.down = true
	q = s.request("")
	q.Prepare = true
	res, err := s.play(q)
	if model.CodeOf(err) != model.CodeNetwork || res.Started {
		t.Fatalf("got %v (%s)", err, model.CodeOf(err))
	}
	if !strings.Contains(err.Error(), "Java 21") || !strings.Contains(err.Error(), "needs a connection") {
		t.Errorf("error %q", err.Error())
	}
	var e *model.Error
	if !errors.As(err, &e) || !strings.Contains(e.Hint, "java_paths") {
		t.Errorf("hint %+v", err)
	}
}

func TestPlayOwnSystemJavaSkipsAdoptium(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	if _, err := s.play(s.request("")); err != nil {
		t.Fatal(err)
	}
	for _, u := range s.services.asked {
		if strings.Contains(u, "adoptium") {
			t.Errorf("Adoptium was asked: %q", u)
		}
	}
	if _, err := os.Stat(filepath.Join(s.gameDir, "java")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a managed Java was installed: %v", err)
	}
}

// A command line that nobody listens to has no progress callback.
func TestPlayOwnAdoptiumWithoutProgress(t *testing.T) {
	s := newPlaySetup(t, playManifest, "")
	s.findJava = noSystemJava
	s.services.adoptium(t)
	q := s.request("")
	q.Progress = nil
	if res, err := s.play(q); err != nil || !res.Started {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(s.gameDir, "java", "temurin-21", ".packdex-java.json")); err != nil {
		t.Fatalf("no managed Java: %v", err)
	}
}
