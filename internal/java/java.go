// Package java chooses the Java that Minecraft needs: it asks Mojang's data for
// the major version, and looks for such a Java on this computer. It never prints.
package java

import (
	"context"
	"crypto/sha1" //nolint:gosec // Mojang publishes SHA-1 for its version files
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mclucy/lucy/javaruntime"

	"github.com/rigerc/packdex/internal/model"
)

const (
	javaManifestURL = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"
	javaMetaHost    = "piston-meta.mojang.com"
	javaMetaLimit   = 16 << 20

	javaWarnNewer model.Code = "java_newer"
	javaWarnPath  model.Code = "java_path"
)

// Source reads Mojang's data over HTTPS. Bodies are not trusted.
type Source interface {
	// Get reads a small file of at most limit bytes.
	Get(ctx context.Context, url string, limit int64) ([]byte, error)
}

// Java is a Java program that was started once to learn its version.
type Java struct {
	Path    string `json:"path"`
	Major   int    `json:"major"`
	Version string `json:"version"`
}

// Query says which Java is wanted and where to look.
type Query struct {
	Major int
	Paths []string // java_paths of config.toml, tried first
}

// VersionData returns Mojang's version JSON of a Minecraft version, checked
// against the SHA-1 that Mojang's version list names for it.
func VersionData(ctx context.Context, src Source, minecraft string) ([]byte, error) {
	if err := model.CheckMinecraft(minecraft); err != nil {
		return nil, err
	}
	var manifest struct {
		Versions []struct {
			ID   string `json:"id"`
			URL  string `json:"url"`
			SHA1 string `json:"sha1"`
		} `json:"versions"`
	}
	body, err := src.Get(ctx, javaManifestURL, javaMetaLimit)
	if err != nil {
		return nil, networkError(err, "cannot read Mojang's version list")
	}
	if err := json.Unmarshal(body, &manifest); err != nil {
		return nil, platformError(err, "Mojang's version list is not valid")
	}
	for _, v := range manifest.Versions {
		if v.ID != minecraft {
			continue
		}
		u, err := url.Parse(v.URL)
		if err != nil || u.Scheme != "https" || u.Host != javaMetaHost || u.User != nil {
			return nil, platformError(nil, "Mojang's version list points outside "+javaMetaHost+" for "+minecraft)
		}
		body, err := src.Get(ctx, v.URL, javaMetaLimit)
		if err != nil {
			return nil, networkError(err, "cannot read Mojang's data for Minecraft "+minecraft)
		}
		sum := sha1.Sum(body) //nolint:gosec // see the import
		if !strings.EqualFold(hex.EncodeToString(sum[:]), v.SHA1) {
			return nil, &model.Error{
				Code: model.CodeIntegrity, Message: "Mojang's data for Minecraft " + minecraft + " does not match its SHA-1",
				Hint: "Try again later", Entries: nil, Err: nil,
			}
		}
		return body, nil
	}
	return nil, &model.Error{
		Code: model.CodeNoVersion, Message: "Mojang lists no Minecraft version " + minecraft,
		Hint: "Check the Minecraft version of the pack", Entries: nil, Err: nil,
	}
}

// RequiredJava returns the major Java version Mojang names for a Minecraft version.
func RequiredJava(ctx context.Context, src Source, minecraft string) (int, error) {
	body, err := VersionData(ctx, src, minecraft)
	if err != nil {
		return 0, err
	}
	var version struct {
		JavaVersion struct {
			MajorVersion int `json:"majorVersion"`
		} `json:"javaVersion"`
	}
	if err := json.Unmarshal(body, &version); err != nil {
		return 0, platformError(err, "Mojang's data for Minecraft "+minecraft+" is not valid")
	}
	major := version.JavaVersion.MajorVersion
	if major < 8 || major > 999 {
		return 0, platformError(nil, "Mojang names no Java version for Minecraft "+minecraft)
	}
	return major, nil
}

// networkError keeps the code of an error from a Source.
func networkError(err error, message string) error {
	var e *model.Error
	if errors.As(err, &e) || errors.Is(err, context.Canceled) {
		return err
	}
	return &model.Error{Code: model.CodeNetwork, Message: message, Hint: "", Entries: nil, Err: err}
}

func platformError(err error, message string) error {
	return &model.Error{Code: model.CodePlatform, Message: message, Hint: "Try again later", Entries: nil, Err: err}
}

// javaLookup is how FindJava learns about this machine; tests replace it.
type javaLookup struct {
	// configured inspects a java_paths entry, a java program or a Java home.
	configured func(context.Context, string) (javaruntime.Runtime, error)
	// discover lists the Java installations of this machine, most wanted first
	// among those of one major version.
	discover func(context.Context) ([]javaruntime.Runtime, error)
}

// FindJava returns the best Java for q, with a warning when only a newer one exists.
func FindJava(ctx context.Context, q Query) (Java, []model.Warning, error) {
	return findJava(ctx, q, javaLookup{configured: probeConfiguredJava, discover: discoverJava})
}

func findJava(ctx context.Context, q Query, look javaLookup) (Java, []model.Warning, error) {
	none := Java{Path: "", Major: 0, Version: ""}
	if q.Major <= 0 {
		return none, nil, &model.Error{Code: model.CodeInternal, Message: "no Java version was asked for", Hint: "", Entries: nil, Err: nil}
	}
	var warnings []model.Warning
	var found []javaruntime.Runtime
	for _, entry := range q.Paths {
		// A relative path would depend on the current folder.
		runtime, err := javaruntime.Runtime{}, errors.New("it is not an absolute path")
		if filepath.IsAbs(entry) {
			runtime, err = look.configured(ctx, entry)
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return none, warnings, fmt.Errorf("looking for Java: %w", ctxErr)
		}
		if err != nil {
			warnings = append(warnings, model.Warning{
				Code: javaWarnPath, Message: fmt.Sprintf("java_paths entry %q does not work: %v", entry, err), Entries: nil,
			})
			continue
		}
		found = append(found, runtime)
	}
	exact := func(r javaruntime.Runtime) bool { return r.Major == q.Major }
	// Look at the rest of the machine only if java_paths does not settle it.
	if !slices.ContainsFunc(found, exact) {
		discovered, err := look.discover(ctx)
		if err != nil {
			return none, warnings, fmt.Errorf("looking for Java: %w", err)
		}
		found = append(found, discovered...)
	}
	if i := slices.IndexFunc(found, exact); i >= 0 {
		return asJava(found[i]), warnings, nil
	}

	best := -1
	for i, r := range found {
		if r.Major > q.Major && (best < 0 || r.Major < found[best].Major) {
			best = i
		}
	}
	if best >= 0 {
		warnings = append(warnings, model.Warning{
			Code: javaWarnNewer,
			Message: fmt.Sprintf("Java %d was not found; using the newer Java %s at %s, which some mods may not support",
				q.Major, found[best].Version, found[best].Executable),
			Entries: nil,
		})
		return asJava(found[best]), warnings, nil
	}
	return none, warnings, javaMissing(q.Major, found, warnings)
}

func asJava(r javaruntime.Runtime) Java {
	return Java{Path: r.Executable, Major: r.Major, Version: r.Version}
}

// probeConfiguredJava starts the Java that a java_paths entry names.
func probeConfiguredJava(ctx context.Context, path string) (javaruntime.Runtime, error) {
	none := javaruntime.Runtime{}
	config := javaruntime.Config{Home: path, ConfigPath: "config.toml"}
	check, err := javaruntime.Select(ctx, config, javaruntime.Requirement{}, nil)
	if err != nil {
		return none, err
	}
	if runtime, ok := check.Selected(); ok {
		return runtime, nil
	}
	return none, errors.New(strings.Join(check.Problems(), "; "))
}

// discoverJava lists this machine's Java installations. The library orders them
// by version, so the ones of JAVA_HOME and PATH are moved to the front.
func discoverJava(ctx context.Context) ([]javaruntime.Runtime, error) {
	found, err := javaruntime.Discover(ctx, nil)
	if err != nil {
		return nil, err
	}
	var preferred []string // homes
	if home := os.Getenv("JAVA_HOME"); filepath.IsAbs(home) {
		preferred = append(preferred, home)
	}
	if program, err := exec.LookPath("java"); err == nil { // fails for relative PATH entries
		if resolved, err := filepath.EvalSymlinks(program); err == nil {
			preferred = append(preferred, filepath.Dir(filepath.Dir(resolved)))
		}
	}
	rank := func(r javaruntime.Runtime) int {
		for i, home := range preferred {
			if resolved, err := filepath.EvalSymlinks(home); err == nil && resolved == r.Home {
				return i
			}
		}
		return len(preferred)
	}
	slices.SortStableFunc(found, func(a, b javaruntime.Runtime) int { return rank(a) - rank(b) })
	return found, nil
}

func javaMissing(major int, found []javaruntime.Runtime, warnings []model.Warning) error {
	const most = 8
	var seen []string
	for i, r := range found {
		if i == most {
			seen = append(seen, fmt.Sprintf("and %d more", len(found)-most))
			break
		}
		seen = append(seen, r.Version+" at "+r.Executable)
	}
	what := "no Java was found"
	if len(seen) > 0 {
		what = "found only " + strings.Join(seen, ", ")
	}
	hint := fmt.Sprintf("Install Java %d, or add the path of its java program to java_paths in config.toml", major)
	for _, w := range warnings {
		hint += "\n" + w.Message
	}
	return &model.Error{
		Code: model.CodeJavaMissing, Message: fmt.Sprintf("Java %d or newer is needed, but %s", major, what),
		Hint: hint, Entries: nil, Err: nil,
	}
}
