package cli_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // the .mrpack format holds sha1
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/cli"
	"github.com/rigerc/packdex/internal/secrets"
	"github.com/rigerc/packdex/internal/testenv"
)

type jsonValue any

func TestMain(m *testing.M) {
	testenv.FastChildren()
	testscript.Main(m, map[string]func(){"packdex": runPackdex, "java": runFakeJava, "fakeprism": runFakePrism})
}

// redirect sends the fixed download host of lock files to the fake server.
type redirect struct{ to *url.URL }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	switch req.URL.Host {
	case "cdn.modrinth.com":
		req = req.Clone(req.Context())
		req.URL.Scheme, req.URL.Host, req.Host = r.to.Scheme, r.to.Host, ""
	case r.to.Host:
	default:
		return nil, errors.New("unexpected test HTTP host: " + req.URL.Host)
	}
	return http.DefaultTransport.RoundTrip(req)
}

func TestRedirectRejectsUnexpectedHost(t *testing.T) {
	to, err := url.Parse("http://127.0.0.1:1234")
	if err != nil {
		t.Fatal(err)
	}
	_, err = (redirect{to: to}).RoundTrip(httptest.NewRequest(http.MethodGet, "https://unexpected.example/test", nil))
	if err == nil {
		t.Fatal("unexpected host was allowed through to the network")
	}
}

// fileStore is a keyring that lasts from one command of a script to the next:
// folder with a file per secret. "" is a system without a keyring, and "locked"
// one that fails.
type fileStore string

func (s fileStore) path(name string) (string, error) {
	switch s {
	case "":
		return "", secrets.ErrUnavailable
	case "locked":
		return "", secrets.ErrTimeout
	}
	return filepath.Join(string(s), name), nil
}

func (s fileStore) Get(_ context.Context, name string) (string, error) {
	path, err := s.path(name)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path) // #nosec G304 -- a test folder
	if errors.Is(err, os.ErrNotExist) {
		return "", secrets.ErrNotFound
	}
	return string(data), err
}

func (s fileStore) Set(_ context.Context, name, value string) error {
	path, err := s.path(name)
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(value), 0o600)
}

func (s fileStore) Delete(_ context.Context, name string) error {
	path, err := s.path(name)
	if err != nil {
		return err
	}
	if err := os.Remove(path); errors.Is(err, os.ErrNotExist) {
		return secrets.ErrNotFound
	} else if err != nil {
		return err
	}
	return nil
}

// runPackdex is the packdex command as the scripts run it.
func runPackdex() {
	server, err := url.Parse(os.Getenv("PACKDEX_TEST_URL"))
	if err != nil {
		os.Exit(99)
	}
	dir, err := os.Getwd()
	if err != nil {
		os.Exit(99)
	}
	os.Exit(cli.Run(context.Background(), cli.Env{
		Version: "test", Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv,
		Environ: os.Environ(),
		Dir:     dir, ConfigPath: os.Getenv("PACKDEX_TEST_CONFIG"),
		Interactive: os.Getenv("PACKDEX_TEST_TTY") != "", StdinTerminal: os.Getenv("PACKDEX_TEST_TTY") != "",
		Secrets: fileStore(os.Getenv("PACKDEX_TEST_KEYRING")),
		Endpoints: app.Endpoints{
			ModDex: server.String() + "/moddex", Modrinth: server.String() + "/v2",
			CurseForge: server.String() + "/cf", GitHub: server.String() + "/gh",
			Transport: redirect{server},
		},
	}, os.Args[1:]))
}

// mod is one file of the fake Modrinth.
type mod struct {
	id, slug, version  string
	client, server     string
	content, served    string
	projectID, fileURL string
}

func newMod(id, slug, server, content, served string) mod {
	projectID, versionID := "P"+id, "V"+id
	return mod{
		id: versionID, slug: slug, version: "2.0", client: "required", server: server,
		content: content, served: served, projectID: projectID,
		fileURL: "https://cdn.modrinth.com/data/" + projectID + "/versions/" + versionID + "/" + slug + ".jar",
	}
}

var mods = []mod{
	newMod("AAAAAAA", "alpha", "required", "alpha jar", "alpha jar"),
	newMod("BBBBBBB", "beta", "unsupported", "beta jar", "beta jar"),
	// The download does not match what the index and the platform promise.
	newMod("CCCCCCC", "broken", "required", "broken jar", "BROKEN JAR"),
	// Only visible with a token; see private.
	newMod("DDDDDDD", "hidden", "required", "hidden jar", "hidden jar"),
}

func hashes(content string) map[string]string {
	a := sha1.Sum([]byte(content)) //nolint:gosec // see the import
	b := sha512.Sum512([]byte(content))
	return map[string]string{"sha1": hex.EncodeToString(a[:]), "sha512": hex.EncodeToString(b[:])}
}

// private hides the project "hidden" as Modrinth does: from the API without the
// token it is not found. The download host must never be sent the token.
func private(next http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, api := r.Header.Get("Authorization"), strings.HasPrefix(r.URL.Path, "/v2/")
		switch {
		case !api && strings.HasPrefix(r.URL.Path, "/data/") && token != "":
			http.Error(w, "the token was sent to the download host", http.StatusTeapot)
		case api && token != "mrp_s3cret" && (strings.Contains(r.RequestURI, "hidden") || strings.Contains(r.RequestURI, "DDDDDDD")):
			http.NotFound(w, r)
		default:
			next.ServeHTTP(w, r)
		}
	}
}

func fakeModrinth(t *testing.T) *httptest.Server {
	t.Helper()
	reply := func(w http.ResponseWriter, v jsonValue) {
		if err := json.NewEncoder(w).Encode(v); err != nil {
			t.Log(err)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v2/version_files", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Hashes    []string `json:"hashes"`
			Algorithm string   `json:"algorithm"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Log(err)
		}
		found := map[string]any{}
		for _, m := range mods {
			h := hashes(m.content)
			for _, want := range body.Hashes {
				if h[body.Algorithm] != want {
					continue
				}
				found[want] = map[string]any{
					"id": m.id, "project_id": m.projectID, "name": m.slug, "version_number": m.version,
					"version_type": "release", "date_published": "2026-01-01T00:00:00Z",
					"game_versions": []string{"1.21.1"}, "loaders": []string{"neoforge"}, "dependencies": []any{},
					"files": []any{map[string]any{"hashes": h, "url": m.fileURL, "filename": m.slug + ".jar", "primary": true, "size": len(m.content)}},
				}
			}
		}
		reply(w, found)
	})
	mux.HandleFunc("GET /v2/projects", func(w http.ResponseWriter, r *http.Request) {
		var found []any
		for _, m := range mods {
			if strings.Contains(r.URL.Query().Get("ids"), m.projectID) {
				found = append(found, map[string]any{
					"id": m.projectID, "slug": m.slug, "project_type": "mod", "title": strings.ToUpper(m.slug[:1]) + m.slug[1:],
					"client_side": m.client, "server_side": m.server, "loaders": []string{"neoforge"},
					"license": map[string]string{"id": "MIT"},
				})
			}
		}
		reply(w, found)
	})
	mux.HandleFunc("GET /v2/project/{id}/version", func(w http.ResponseWriter, r *http.Request) {
		for _, m := range mods {
			if r.PathValue("id") != m.projectID && r.PathValue("id") != m.slug {
				continue
			}
			h := hashes(m.content)
			reply(w, []any{map[string]any{
				"id": m.id, "project_id": m.projectID, "name": m.slug, "version_number": m.version,
				"version_type": "release", "date_published": "2026-01-01T00:00:00Z",
				"game_versions": []string{"1.21.1"}, "loaders": []string{"neoforge"}, "dependencies": []any{},
				"files": []any{map[string]any{"hashes": h, "url": m.fileURL, "filename": m.slug + ".jar", "primary": true, "size": len(m.content)}},
			}})
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("GET /v2/project/{id}", func(w http.ResponseWriter, r *http.Request) {
		for _, m := range mods {
			if r.PathValue("id") != m.projectID && r.PathValue("id") != m.slug {
				continue
			}
			reply(w, map[string]any{
				"id": m.projectID, "slug": m.slug, "project_type": "mod", "title": strings.ToUpper(m.slug[:1]) + m.slug[1:],
				"client_side": m.client, "server_side": m.server, "loaders": []string{"neoforge"},
				"license": map[string]string{"id": "MIT"},
			})
			return
		}
		http.NotFound(w, r)
	})
	for _, m := range mods {
		u, err := url.Parse(m.fileURL)
		if err != nil {
			t.Fatal(err)
		}
		mux.HandleFunc("GET "+u.Path, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(m.served))
		})
	}
	server := httptest.NewServer(private(mux))
	t.Cleanup(server.Close)
	return server
}

func writeMrpack(path, name string, files []mod, overrides map[string]string) error {
	var index []any
	for _, m := range files {
		index = append(index, map[string]any{
			"path": "mods/" + m.slug + ".jar", "hashes": hashes(m.content), "downloads": []string{m.fileURL},
			"fileSize": len(m.content),
		})
	}
	data, err := json.Marshal(map[string]any{
		"formatVersion": 1, "game": "minecraft", "versionId": "1.0.0", "name": name,
		"dependencies": map[string]string{"minecraft": "1.21.1", "neoforge": "21.1.200"},
		"files":        index,
	})
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	overrides["modrinth.index.json"] = string(data)
	for entry, content := range overrides {
		w, err := zw.Create(entry)
		if err != nil {
			return err
		}
		if _, err := w.Write([]byte(content)); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o600)
}

func TestScripts(t *testing.T) {
	server := fakeModrinth(t)
	testscript.Run(t, testscript.Params{
		Dir: "testdata/script",
		Setup: func(e *testscript.Env) error {
			work := e.WorkDir
			for name, value := range map[string]string{
				"PACKDEX_TEST_URL": server.URL, "PACKDEX_TEST_CONFIG": filepath.Join(work, "user", "config.toml"),
				"HOME": filepath.Join(work, "home"), "XDG_CACHE_HOME": filepath.Join(work, "cache"),
				"LocalAppData": filepath.Join(work, "cache"), "USERPROFILE": filepath.Join(work, "home"),
				// Git's file URLs have slashes, and one before a drive letter.
				"WORK_URL":          "file:///" + strings.TrimPrefix(filepath.ToSlash(work), "/"),
				"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
				"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.invalid",
				"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.invalid",
				"PACKDEX_TEST_LAUNCHER_LOG": filepath.Join(work, "launcher.log"),
				// The scripts start with an empty environment.
				"GORACE": os.Getenv("GORACE"),
			} {
				e.Setenv(name, value)
			}
			err := writeMrpack(filepath.Join(work, "pack.mrpack"), "Test Pack", mods[:2],
				map[string]string{"overrides/config/alpha.toml": "level = 1\n", "server-overrides/server.properties": "motd=hi\n"})
			if err != nil {
				return err
			}
			return writeMrpack(filepath.Join(work, "corrupt.mrpack"), "Corrupt", mods[2:3], map[string]string{})
		},
		Cmds: map[string]func(*testscript.TestScript, bool, []string){
			// fails <exit code> <command> [args...]
			"fails": func(ts *testscript.TestScript, neg bool, args []string) {
				if neg || len(args) < 2 {
					ts.Fatalf("usage: fails code command [args...]")
				}
				want, err := strconv.Atoi(args[0])
				ts.Check(err)
				got := 0
				var exit *exec.ExitError
				if err := ts.Exec(args[1], args[2:]...); errors.As(err, &exit) {
					got = exit.ExitCode()
				} else {
					ts.Check(err)
				}
				if got != want {
					ts.Fatalf("exit code %d, want %d", got, want)
				}
			},
			// replace <file> <old> <new>
			"replace": func(ts *testscript.TestScript, _ bool, args []string) {
				if len(args) != 3 {
					ts.Fatalf("usage: replace file old new")
				}
				path := ts.MkAbs(args[0])
				data := ts.ReadFile(path)
				if !strings.Contains(data, args[1]) {
					ts.Fatalf("%s does not hold %q", args[0], args[1])
				}
				replacement := strings.ReplaceAll(args[2], `\n`, "\n")
				ts.Check(os.WriteFile(path, []byte(strings.Replace(data, args[1], replacement, 1)), 0o600))
			},
		},
	})
}
