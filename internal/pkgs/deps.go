package pkgs

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/asuka/internal/cachedir"
)

// Dependencies (rfcs/0019): a package is a git repository at a tag (or
// a commit), the package's directory in it when it isn't the root, and
// the hash of its files:
//
//	charts = "https://github.com/acme/charts@v1.3.0#sha256:9f2c…"
//	icons = "https://github.com/acme/mono@v2.0.1/icons#sha256:41ab…"
//	colors = "../colors"
//
// Nothing is resolved: what asuka.toml names is what's built, and the
// hashes are the lock. The hash is of the files, however they arrive
// (a GitHub, GitLab or Codeberg tag's tarball, git), so a moved tag or a
// changed download doesn't match, and nothing from it is used. Fetched
// packages are kept in the build cache by hash, once per computer.

// A Dep is a dependency as asuka.toml says it.
type Dep struct {
	Key  string // its name in [dependencies]
	Path string // a directory, for a path dependency ("../colors"); "" otherwise
	Repo string // https://github.com/acme/charts
	Ref  string // v1.3.0, or a commit
	Sub  string // the package's directory in the repository ("icons"), "" for its root
	Hash string // sha256:<hex>, the files' (HashDir)
}

// ParseDep reads a dependency's spec.
func ParseDep(key, spec string) (Dep, error) {
	d := Dep{Key: key}
	if err := CheckName(key); err != nil {
		return d, err
	}
	if spec == "" {
		return d, fmt.Errorf("%s: an empty dependency: a repository at a version (https://github.com/acme/charts@v1.0.0#sha256:…) or a directory (../charts)", key)
	}
	if strings.HasPrefix(spec, ".") || strings.HasPrefix(spec, "/") || filepath.IsAbs(spec) {
		d.Path = spec
		return d, nil
	}
	rest, hash, hasHash := strings.Cut(spec, "#")
	if hasHash {
		if !strings.HasPrefix(hash, "sha256:") || len(hash) != len("sha256:")+64 {
			return d, fmt.Errorf("%s: %s: its hash is sha256: and 64 hex digits", key, spec)
		}
		if _, err := hex.DecodeString(strings.TrimPrefix(hash, "sha256:")); err != nil {
			return d, fmt.Errorf("%s: %s: its hash is sha256: and 64 hex digits", key, spec)
		}
		d.Hash = hash
	}
	at := strings.LastIndex(rest, "@")
	if at < 0 || at < strings.Index(rest, "://")+3 {
		return d, fmt.Errorf("%s: %s: a repository's URL, then @ and a tag (https://github.com/acme/charts@v1.0.0)", key, spec)
	}
	repo, ref := rest[:at], rest[at+1:]
	if r, sub, ok := strings.Cut(ref, "/"); ok {
		ref, d.Sub = r, strings.Trim(sub, "/")
	}
	u, err := url.Parse(repo)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "ssh" && u.Scheme != "file") || u.Host == "" && u.Scheme != "file" {
		return d, fmt.Errorf("%s: %s: a repository's URL (https://…)", key, spec)
	}
	if ref == "" {
		return d, fmt.Errorf("%s: %s: no tag after @", key, spec)
	}
	if d.Sub != "" && (path.IsAbs(d.Sub) || strings.Contains("/"+d.Sub+"/", "/../")) {
		return d, fmt.Errorf("%s: %s: its directory isn't inside the repository", key, spec)
	}
	d.Repo, d.Ref = strings.TrimSuffix(strings.TrimSuffix(repo, "/"), ".git"), ref
	return d, nil
}

// String is the spec asuka.toml says it with.
func (d Dep) String() string {
	if d.Path != "" {
		return d.Path
	}
	s := d.Repo + "@" + d.Ref
	if d.Sub != "" {
		s += "/" + d.Sub
	}
	if d.Hash != "" {
		s += "#" + d.Hash
	}
	return s
}

// gitRef is the repository's ref d names: a package in a directory
// (Sub) is tagged sub/v1.2.0, as asuka pkg publish tags it (and Go a
// module in one); a commit is itself.
func (d Dep) gitRef() string {
	if d.Sub != "" {
		if _, err := ParseVersion(strings.TrimPrefix(d.Ref, "v")); err == nil && strings.HasPrefix(d.Ref, "v") {
			return d.Sub + "/" + d.Ref
		}
	}
	return d.Ref
}

// Where says where the package is, for a message: the repository at the
// tag, or the directory.
func (d Dep) Where() string {
	if d.Path != "" {
		return d.Path
	}
	s := d.Repo + "@" + d.Ref
	if d.Sub != "" {
		s += "/" + d.Sub
	}
	return s
}

// HashDir is the hash of the files in dir: SHA-256 over a line for each
// regular file, sorted by its path (from dir, with /): its contents'
// SHA-256 in hex, two spaces and the path, as Go's module hashes are
// made. A .git directory is left out.
func HashDir(dir string) (string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() && e.Name() == ".git" {
			return filepath.SkipDir
		}
		if e.Type().IsRegular() {
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	h := sha256.New()
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%x  %s\n", sha256.Sum256(b), f)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// CacheDir is where fetched packages' files are kept, a directory each
// named by its files' hash: ASUKA_PKG_CACHE, else the build cache's.
func CacheDir() string {
	if d := os.Getenv("ASUKA_PKG_CACHE"); d != "" {
		return d
	}
	return cachedir.Path("pkg")
}

func cached(hash string) string {
	return filepath.Join(CacheDir(), strings.TrimPrefix(hash, "sha256:"))
}

// Fetch is the directory of d's files: a path dependency's (from dir,
// the manifest's), else the cache's, fetched there once and checked
// against d's hash.
func Fetch(d Dep, dir string) (string, error) {
	if d.Path != "" {
		p := d.Path
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, filepath.FromSlash(p))
		}
		if _, err := os.Stat(filepath.Join(p, ManifestFile)); err != nil {
			return "", fmt.Errorf("%s: %s has no %s", d.Key, d.Path, ManifestFile)
		}
		return p, nil
	}
	if d.Hash == "" {
		return "", fmt.Errorf("%s: %s has no hash: asuka add %s writes the line with it", d.Key, d.Where(), d.Where())
	}
	out := cached(d.Hash)
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	tmp, hash, err := Download(d)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if hash != d.Hash {
		return "", fmt.Errorf("%s: %s's files aren't the ones asuka.toml names (%s, not %s): the tag moved or the download changed; nothing from it is used (asuka update %s sees what's there)", d.Key, d.Where(), hash, d.Hash, d.Key)
	}
	if err := keep(tmp, out); err != nil {
		return "", err
	}
	return out, nil
}

// Keep puts a fetched package's files (dir, hashed hash) in the cache,
// for a later Fetch, and returns where.
func Keep(dir, hash string) (string, error) {
	out := cached(hash)
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	return out, keep(dir, out)
}

func keep(dir, out string) error {
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	staged, err := os.MkdirTemp(filepath.Dir(out), ".fetch-")
	if err != nil {
		return err
	}
	if err := copyTree(dir, staged); err != nil {
		os.RemoveAll(staged)
		return err
	}
	if err := os.Rename(staged, out); err != nil {
		os.RemoveAll(staged)
		if _, e := os.Stat(out); e == nil {
			return nil // another process kept it first
		}
		return err
	}
	return nil
}

func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		if e.IsDir() {
			if e.Name() == ".git" {
				return filepath.SkipDir
			}
			return os.MkdirAll(dst, 0o755)
		}
		if !e.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
}

// Download fetches d's files into a new temporary directory (the
// package's directory of the repository: Sub's) and hashes them; the
// caller removes the directory.
func Download(d Dep) (dir, hash string, err error) {
	if d.Path != "" {
		return "", "", fmt.Errorf("%s is a directory, not a repository", d.Path)
	}
	root, err := os.MkdirTemp("", "asuka-pkg-")
	if err != nil {
		return "", "", err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(root)
		}
	}()
	if u := tarballURL(d.Repo, d.gitRef()); u != "" {
		err = fetchTarball(u, root)
	} else {
		err = fetchGit(d.Repo, d.gitRef(), root)
	}
	if err != nil {
		return "", "", fmt.Errorf("%s: %v", d.Where(), err)
	}
	pkg := root
	if d.Sub != "" {
		pkg = filepath.Join(root, filepath.FromSlash(d.Sub))
	}
	if _, err := os.Stat(filepath.Join(pkg, ManifestFile)); err != nil {
		return "", "", fmt.Errorf("%s: no %s there: a package's directory has one", d.Where(), ManifestFile)
	}
	if d.Sub != "" {
		// Only the package's directory: moved out of the repository's.
		only, err := os.MkdirTemp("", "asuka-pkg-")
		if err != nil {
			return "", "", err
		}
		if err := copyTree(pkg, only); err != nil {
			os.RemoveAll(only)
			return "", "", err
		}
		os.RemoveAll(root)
		root, pkg = only, only
	}
	hash, err = HashDir(pkg)
	return pkg, hash, err
}

// tarballURL is where a GitHub, GitLab or Codeberg repository's tag is a
// tarball; "" for another host (fetched with git).
func tarballURL(repo, ref string) string {
	u, err := url.Parse(repo)
	if err != nil || u.Scheme != "https" {
		return ""
	}
	p := strings.Trim(u.Path, "/")
	name := path.Base(p)
	switch u.Host {
	case "github.com":
		if os.Getenv("GITHUB_TOKEN") != "" {
			return "https://api.github.com/repos/" + p + "/tarball/" + url.PathEscape(ref)
		}
		return "https://codeload.github.com/" + p + "/tar.gz/" + url.PathEscape(ref)
	case "gitlab.com":
		return "https://gitlab.com/" + p + "/-/archive/" + url.PathEscape(ref) + "/" + name + "-" + url.PathEscape(ref) + ".tar.gz"
	case "codeberg.org":
		return "https://codeberg.org/" + p + "/archive/" + url.PathEscape(ref) + ".tar.gz"
	}
	return ""
}

var httpClient = &http.Client{Timeout: 5 * time.Minute}

func fetchTarball(u, dir string) error {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return err
	}
	if tok := os.Getenv("GITHUB_TOKEN"); tok != "" && strings.HasPrefix(u, "https://api.github.com/") {
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Accept", "application/vnd.github+json")
	} else if login, pass, ok := netrcFor(req.URL.Hostname()); ok {
		req.SetBasicAuth(login, pass)
	}
	req.Header.Set("User-Agent", "asuka")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("GET %s: %s (no such tag, or a private repository: ~/.netrc, or GITHUB_TOKEN for GitHub's)", u, resp.Status)
	}
	return extractTarball(resp.Body, dir)
}

// extractTarball writes a .tar.gz's regular files into dir, its top
// directory (a forge's repo-tag/) left out. Links, and paths outside
// dir, aren't written.
func extractTarball(r io.Reader, dir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(path.Clean("/"+h.Name), "/")
		if _, rest, ok := strings.Cut(name, "/"); ok {
			name = rest
		} else {
			continue // the top directory itself
		}
		if name == "" || strings.HasPrefix(name, "../") {
			continue
		}
		dst := filepath.Join(dir, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			f, err := os.Create(dst)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
		}
	}
}

func fetchGit(repo, ref, dir string) error {
	git := func(args ...string) error {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %v\n%s", strings.Join(args, " "), err, bytes.TrimSpace(out))
		}
		return nil
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"remote", "add", "origin", repo},
		{"fetch", "-q", "--depth", "1", "origin", ref},
		{"-c", "advice.detachedHead=false", "checkout", "-q", "FETCH_HEAD"},
	} {
		if err := git(args...); err != nil {
			return err
		}
	}
	return os.RemoveAll(filepath.Join(dir, ".git"))
}

// netrcFor is ~/.netrc's login and password for host.
func netrcFor(host string) (login, password string, ok bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", false
	}
	f, err := os.Open(filepath.Join(home, ".netrc"))
	if err != nil {
		return "", "", false
	}
	defer f.Close()
	var words []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		words = append(words, strings.Fields(sc.Text())...)
	}
	in := false
	for i := 0; i+1 < len(words); i++ {
		switch words[i] {
		case "machine":
			in = words[i+1] == host
			i++
		case "default":
			in = true
		case "login":
			if in {
				login = words[i+1]
			}
			i++
		case "password":
			if in {
				password = words[i+1]
				ok = true
			}
			i++
		}
		if ok && login != "" {
			return login, password, true
		}
	}
	return login, password, ok
}

// Tags are a repository's version tags, newest first: v1.2.0, or
// sub/v1.2.0 for the package in its directory sub, as git ls-remote
// lists them; each as the version it names.
func Tags(repo, sub string) ([]string, error) {
	cmd := exec.Command("git", "ls-remote", "--tags", "--refs", repo)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		msg := ""
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			msg = strings.TrimSpace(string(ee.Stderr))
		}
		return nil, fmt.Errorf("listing %s's tags: %v %s", repo, err, msg)
	}
	prefix := "v"
	if sub != "" {
		prefix = sub + "/v"
	}
	type tv struct {
		tag string
		v   Version
	}
	var tags []tv
	for _, l := range strings.Split(string(out), "\n") {
		_, ref, ok := strings.Cut(l, "\t")
		if !ok {
			continue
		}
		tag := strings.TrimPrefix(ref, "refs/tags/")
		if !strings.HasPrefix(tag, prefix) {
			continue
		}
		v, err := ParseVersion(strings.TrimPrefix(tag, prefix))
		if err != nil {
			continue
		}
		tags = append(tags, tv{tag, v})
	}
	sort.Slice(tags, func(i, j int) bool { return tags[i].v.Compare(tags[j].v) > 0 })
	var outTags []string
	for _, t := range tags {
		outTags = append(outTags, t.tag)
	}
	return outTags, nil
}

// TagRef is the part of a tag a Dep's Ref is: v1.2.0 of icons/v1.2.0
// (the directory is the Dep's Sub).
func TagRef(tag, sub string) string {
	if sub != "" {
		return strings.TrimPrefix(tag, sub+"/")
	}
	return tag
}
