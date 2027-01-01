//go:build unix

package bazeldebug

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/albertocavalcante/dap-go/pathmap"
)

func TestOutputBaseObservation(t *testing.T) {
	root := t.TempDir()
	ws := filepath.Join(root, "ws")
	alias := filepath.Join(root, "link")
	if err := os.Mkdir(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(ws, alias); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(root, "out")
	other := filepath.Join(root, "actual")
	makeOutputTree(t, other, "pkg")
	external := filepath.Join(other, "external", "pkg", "rules.bzl")
	pinned := NewPathResolver(PathResolverConfig{WorkspaceRoot: alias, OutputBase: base})
	if _, changed := pinned.ObserveServerPath(external); changed {
		t.Error("server path replaced a pinned output base")
	}
	if got, provisional := pinned.OutputBase(); got != base || provisional {
		t.Errorf("pinned base became (%q, %v)", got, provisional)
	}

	r := NewPathResolver(PathResolverConfig{WorkspaceRoot: alias, OutputBase: base, OutputBaseProvisional: true})
	for _, p := range []string{
		filepath.Join(alias, "external", "pkg", "rules.bzl"),
		filepath.Join(ws, "subdir", "external", "pkg", "rules.bzl"),
		"relative/external/pkg/rules.bzl",
		other + "/external/pkg/../../rules.bzl",
	} {
		if _, changed := r.ObserveServerPath(p); changed {
			t.Errorf("inferred output base from %q", p)
		}
		if got, provisional := r.OutputBase(); got != base || !provisional {
			t.Fatalf("workspace observation changed provisional base to (%q, %v)", got, provisional)
		}
	}
	if got, changed := r.ObserveServerPath(external); !changed || got != other {
		t.Fatalf("valid recovery = (%q, %v)", got, changed)
	}
	if got, provisional := r.OutputBase(); got != other || provisional {
		t.Fatalf("recovered base = (%q, %v)", got, provisional)
	}
}

func TestExternalScanReplacesOldMappings(t *testing.T) {
	for _, mode := range []string{"new base", "removed directory", "scan error"} {
		t.Run(mode, func(t *testing.T) {
			base := t.TempDir()
			ext := filepath.Join(base, "external")
			if err := os.Mkdir(ext, 0o700); err != nil {
				t.Fatal(err)
			}
			target := t.TempDir()
			if err := os.Symlink(target, filepath.Join(ext, "pkg")); err != nil {
				t.Fatal(err)
			}
			r := NewPathResolver(PathResolverConfig{OutputBase: base, OutputBaseProvisional: true})
			local := filepath.Join(target, "rules.bzl")
			old := filepath.Join(ext, "pkg", "rules.bzl")
			if !slices.Contains(r.ToServerCandidates(local), old) {
				t.Fatal("missing initial mapping")
			}
			if mode == "new base" {
				next := t.TempDir()
				makeOutputTree(t, next, "other")
				if _, changed := r.ObserveServerPath(filepath.Join(next, "external", "other", "defs.bzl")); !changed {
					t.Fatal("base unchanged")
				}
			} else {
				if err := os.RemoveAll(ext); err != nil {
					t.Fatal(err)
				}
				if mode == "scan error" {
					if err := os.WriteFile(ext, nil, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if err := r.ScanExternalRepos(); (err != nil) != (mode == "scan error") {
					t.Fatalf("rescan: %v", err)
				}
			}
			if r.ToClient(old) != old || slices.Contains(r.ToServerCandidates(local), old) {
				t.Fatal("obsolete external mapping survived scan")
			}
		})
	}
}

func TestRelativeWorkspaceAndExternalSource(t *testing.T) {
	root := t.TempDir()
	ws := filepath.Join(root, "ws")
	alias := filepath.Join(root, "link")
	out := filepath.Join(root, "out")
	if err := os.MkdirAll(filepath.Join(out, "external"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, "dep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(ws, alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(ws, "dep"), filepath.Join(out, "external", "dep")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(alias)
	cwd := NewPathResolver(PathResolverConfig{WorkspaceRoot: "."})
	if _, changed := cwd.ObserveServerPath(filepath.Join(ws, "external", "pkg", "rules.bzl")); changed {
		t.Error("inferred output base from relative workspace")
	}
	r := NewPathResolver(PathResolverConfig{WorkspaceRoot: alias, OutputBase: out})
	got := r.ToClient(filepath.Join(out, "external", "dep", "rules.bzl"))
	if want := filepath.Join(alias, "dep", "rules.bzl"); got != want {
		t.Fatalf("source mapped to %q, want lexical workspace path %q", got, want)
	}
}

func TestObservationPreparedBeforeExplicitPin(t *testing.T) {
	r := NewPathResolver(PathResolverConfig{})
	observed := t.TempDir()
	makeOutputTree(t, observed, "pkg")
	snapshot, ok := r.prepareObservation(filepath.Join(observed, "external", "pkg", "rules.bzl"))
	if !ok {
		t.Fatal("did not recognize an external path for an unknown base")
	}
	if got, _ := r.previewOutputBase(snapshot).OutputBase(); got != observed {
		t.Fatalf("preview base = %q, want %q", got, observed)
	}
	if got, _ := r.OutputBase(); got != "" {
		t.Fatalf("preview published %q before confirmation", got)
	}
	pinned := t.TempDir()
	if !r.UpdateOutputBase(pinned) {
		t.Fatal("failed to pin explicit base")
	}
	if r.installOutputBase(snapshot, true) {
		t.Fatal("older observation replaced the explicit pin")
	}
	if got, provisional := r.OutputBase(); got != pinned || provisional {
		t.Fatalf("base after delayed observation = (%q, %v)", got, provisional)
	}
}

func TestLocalSourceNavigation(t *testing.T) {
	root := evalSymlinksBestEffort(t.TempDir())
	ws := filepath.Join(root, "ws")
	editor := filepath.Join(root, "editor")
	out := filepath.Join(root, "output")
	external := filepath.Join(out, "external")
	outside := filepath.Join(root, "other")
	for _, dir := range []string{ws, external, outside} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "rules.bzl"), []byte("x = 42\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{
		editor:                              ws,
		filepath.Join(ws, "local.bzl"):      "rules.bzl",
		filepath.Join(ws, "escape.bzl"):     "../other/rules.bzl",
		filepath.Join(external, "inferred"): outside,
		filepath.Join(external, "local"):    ws,
	} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	r := NewPathResolver(PathResolverConfig{WorkspaceRoot: editor, OutputBase: out})
	for _, tc := range []struct{ file, want string }{
		{filepath.Join(ws, "rules.bzl"), filepath.Join(editor, "rules.bzl")},
		{filepath.Join(ws, "local.bzl"), filepath.Join(editor, "local.bzl")},
		{filepath.Join(external, "local", "rules.bzl"), filepath.Join(editor, "rules.bzl")},
		{filepath.Join(ws, "escape.bzl"), ""},
		{filepath.Join(ws, "missing.bzl"), ""},
		{filepath.Join(outside, "rules.bzl"), ""},
		{filepath.Join(external, "inferred", "rules.bzl"), ""},
		{"relative.bzl", ""},
		{"/DEFAULT.WORKSPACE", ""},
		{"<builtin>", ""},
	} {
		src := r.ToClientSource(tc.file)
		if src == nil || src.Name != filepath.Base(tc.file) || src.Path != tc.want {
			t.Errorf("%s: source = %+v, want path %q", tc.file, src, tc.want)
		} else if tc.want == "" && (src.PresentationHint != "deemphasize" || (!IsSyntheticPath(tc.file) && src.Origin == "")) {
			t.Errorf("%s: expected unavailable source with guidance, got %+v", tc.file, src)
		}
	}
}

func TestSourceRechecksReplacedLink(t *testing.T) {
	ws, outside := t.TempDir(), t.TempDir()
	for _, dir := range []string{ws, outside} {
		if err := os.WriteFile(filepath.Join(dir, "lib.bzl"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(ws, "alias.bzl")
	if err := os.Symlink("lib.bzl", link); err != nil {
		t.Fatal(err)
	}
	r := NewPathResolver(PathResolverConfig{WorkspaceRoot: ws})
	if src := r.ToClientSource(link); src == nil || src.Path != link {
		t.Fatalf("missing local link: %+v", src)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "lib.bzl"), link); err != nil {
		t.Fatal(err)
	}
	if src := r.ToClientSource(link); src == nil || src.Path != "" || src.Origin == "" {
		t.Fatalf("replaced link should be unavailable: %+v", src)
	}
}

func TestExplicitSourceMappingWinsBothWays(t *testing.T) {
	root := evalSymlinksBestEffort(t.TempDir())
	out := filepath.Join(root, "out")
	if err := os.Symlink(root, out); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(out, "external")
	oldDir := filepath.Join(root, "old")
	newDir := filepath.Join(root, "new")
	for _, dir := range []string{oldDir, newDir, external} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "rules.bzl"), []byte("x = 42\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, repo := range []string{"pkg", "alias", "second"} {
		if err := os.Symlink(oldDir, filepath.Join(external, repo)); err != nil {
			t.Fatal(err)
		}
	}
	server := filepath.Join(external, "pkg", "rules.bzl")
	resolvedServer := filepath.Join(evalSymlinksBestEffort(out), "external", "pkg", "rules.bzl")
	oldFile := filepath.Join(oldDir, "rules.bzl")
	newFile := filepath.Join(newDir, "rules.bzl")
	for _, tc := range []struct {
		name string
		cfg  PathResolverConfig
	}{
		{"repoMappings", PathResolverConfig{RepoMappings: map[string]string{"@pkg": newDir}}},
		{"substitutePath", PathResolverConfig{SubstitutePath: []pathmap.Rule{{Client: newDir, Server: filepath.Dir(server)}}}},
		{"substitutePath over repoMappings", PathResolverConfig{
			RepoMappings:   map[string]string{"pkg": oldDir},
			SubstitutePath: []pathmap.Rule{{Client: newDir, Server: filepath.Dir(server)}},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.cfg.OutputBase = out
			r := NewPathResolver(tc.cfg)
			for _, candidate := range []string{server, resolvedServer} {
				if src := r.ToClientSource(candidate); src == nil || src.Path != newFile {
					t.Fatalf("%s: source = %+v, want %q", candidate, src, newFile)
				}
			}
			if got := r.ToServerCandidates(newFile); !slices.Contains(got, server) || !slices.Contains(got, resolvedServer) {
				t.Errorf("missing lexical or resolved explicit mapping in %v", got)
			}
			if got := r.ToServerCandidates(newFile); slices.Contains(got, filepath.Join(out, "out", "external", "pkg", "rules.bzl")) {
				t.Errorf("spurious nested output base alias: %v", got)
			}
			got := r.ToServerCandidates(oldFile)
			if slices.Contains(got, server) || slices.Contains(got, resolvedServer) {
				t.Errorf("stale alias for old checkout in %v", got)
			}
			for _, alias := range []string{"alias", "second"} {
				if !slices.Contains(got, filepath.Join(external, alias, "rules.bzl")) {
					t.Errorf("missing valid alias %s in %v", alias, got)
				}
			}
		})
	}
}

func makeOutputTree(t *testing.T, base, repo string) {
	t.Helper()
	for _, dir := range []string{"execroot", filepath.Join("external", repo)} {
		if err := os.MkdirAll(filepath.Join(base, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUnrelatedExternalPathCannotPinOutputBase(t *testing.T) {
	root := t.TempDir()
	for _, kind := range []string{"missing", "scan error", "vendor", "wrong repository"} {
		t.Run(kind, func(t *testing.T) {
			first := t.TempDir()
			switch kind {
			case "scan error":
				if err := os.Mkdir(filepath.Join(first, "execroot"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(first, "external"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			case "vendor":
				if err := os.MkdirAll(filepath.Join(first, "external", "pkg"), 0o700); err != nil {
					t.Fatal(err)
				}
			case "wrong repository":
				makeOutputTree(t, first, "unrelated")
			}
			r := NewPathResolver(PathResolverConfig{WorkspaceRoot: root})
			if _, changed := r.ObserveServerPath(filepath.Join(first, "external", "pkg", "rules.bzl")); changed {
				t.Error("unrelated path pinned the output base")
			}
			actual := t.TempDir()
			makeOutputTree(t, actual, "pkg")
			if got, changed := r.ObserveServerPath(filepath.Join(actual, "external", "pkg", "rules.bzl")); !changed || got != actual {
				t.Fatalf("did not recover the real base, got %q, changed %t", got, changed)
			}
		})
	}
}

// "@@" is how Bazel writes canonical repository names.
func TestRepoMappingNamePrefixes(t *testing.T) {
	root := t.TempDir()
	local := filepath.Join(root, "rules_go")
	base := filepath.Join(root, "ob")
	want := filepath.Join(base, "external", "rules_go+", "go", "def.bzl")
	for _, key := range []string{"rules_go+", "@rules_go+", "@@rules_go+", " @@rules_go+ "} {
		r := NewPathResolver(PathResolverConfig{OutputBase: base, RepoMappings: map[string]string{key: local}})
		got := r.ToServerCandidates(filepath.Join(local, "go", "def.bzl"))
		if !slices.Contains(got, want) {
			t.Errorf("key %q: candidates %v, want %q", key, got, want)
		}
	}
}

// A disk or folder named external may sit above the output base.
func TestOutputBaseUnderExternalDirectory(t *testing.T) {
	base := filepath.Join(t.TempDir(), "external", "ob")
	makeOutputTree(t, base, "rules_go+")
	r := NewPathResolver(PathResolverConfig{})
	got, changed := r.ObserveServerPath(filepath.Join(base, "external", "rules_go+", "go", "def.bzl"))
	if !changed || got != base {
		t.Fatalf("ObserveServerPath = (%q, %v), want %q", got, changed, base)
	}
}

// A repository may itself hold a tree that looks like an output base.
func TestOutputBaseIsOutermostConfirmed(t *testing.T) {
	base := filepath.Join(t.TempDir(), "ob")
	makeOutputTree(t, base, "rules_go+")
	inner := filepath.Join(base, "external", "rules_go+")
	makeOutputTree(t, inner, "dep+")
	r := NewPathResolver(PathResolverConfig{})
	got, changed := r.ObserveServerPath(filepath.Join(inner, "external", "dep+", "def.bzl"))
	if !changed || got != base {
		t.Fatalf("ObserveServerPath = (%q, %v), want %q", got, changed, base)
	}
}

func TestPreparedObservationContract(t *testing.T) {
	base := t.TempDir()
	makeOutputTree(t, base, "pkg")
	path := filepath.Join(base, "external", "pkg", "rules.bzl")
	t.Run("preview and commit", func(t *testing.T) {
		r := NewPathResolver(PathResolverConfig{})
		o, ok := r.PrepareObservation(path)
		if !ok {
			t.Fatal("observation unavailable")
		}
		if o.OutputBase() != base {
			t.Fatalf("candidate base = %q", o.OutputBase())
		}
		if got, _ := o.Preview().OutputBase(); got != base {
			t.Fatalf("preview base = %q", got)
		}
		if got, _ := r.OutputBase(); got != "" {
			t.Fatalf("preview published %q", got)
		}
		if changed, accepted := o.Commit(); !changed || !accepted {
			t.Fatalf("commit = (%v, %v)", changed, accepted)
		}
		if got, provisional := r.OutputBase(); got != base || provisional {
			t.Fatalf("committed base = (%q, %v)", got, provisional)
		}
		if changed, accepted := o.Commit(); changed || accepted {
			t.Fatalf("reused candidate = (%v, %v)", changed, accepted)
		}
	})
	t.Run("explicit update wins", func(t *testing.T) {
		r := NewPathResolver(PathResolverConfig{})
		o, ok := r.PrepareObservation(path)
		if !ok {
			t.Fatal("observation unavailable")
		}
		pinned := t.TempDir()
		r.UpdateOutputBase(pinned)
		if changed, accepted := o.Commit(); changed || accepted {
			t.Fatalf("stale commit = (%v, %v)", changed, accepted)
		}
		if got, provisional := r.OutputBase(); got != pinned || provisional {
			t.Fatalf("lost explicit base: %q, %v", got, provisional)
		}
	})
	t.Run("competing scan invalidates", func(t *testing.T) {
		r := NewPathResolver(PathResolverConfig{})
		o, ok := r.PrepareObservation(path)
		if !ok {
			t.Fatal("observation unavailable")
		}
		if err := r.ScanExternalRepos(); err != nil {
			t.Fatal(err)
		}
		if changed, accepted := o.Commit(); changed || accepted {
			t.Fatalf("stale commit = (%v, %v)", changed, accepted)
		}
		if got, _ := r.OutputBase(); got != "" {
			t.Fatalf("stale scan result published %q", got)
		}
	})
	t.Run("invalid input", func(t *testing.T) {
		r := NewPathResolver(PathResolverConfig{})
		for _, p := range []string{"", "relative/external/pkg/rules.bzl", "<builtin>", filepath.Join(t.TempDir(), "external", "pkg", "x.bzl")} {
			if _, ok := r.PrepareObservation(p); ok {
				t.Errorf("accepted %q", p)
			}
		}
	})
	t.Run("matching provisional base", func(t *testing.T) {
		r := NewPathResolver(PathResolverConfig{OutputBase: base, OutputBaseProvisional: true})
		first, ok := r.PrepareObservation(path)
		if !ok {
			t.Fatal("first observation unavailable")
		}
		second, ok := r.PrepareObservation(path)
		if !ok {
			t.Fatal("second observation unavailable")
		}
		if changed, accepted := first.Commit(); changed || !accepted {
			t.Fatalf("confirmation = (%v, %v)", changed, accepted)
		}
		if changed, accepted := second.Commit(); changed || accepted {
			t.Fatalf("old confirmation = (%v, %v)", changed, accepted)
		}
		if got, provisional := r.OutputBase(); got != base || provisional {
			t.Fatalf("base = %q, %v", got, provisional)
		}
	})
}

func TestSourceRootContract(t *testing.T) {
	ws := t.TempDir()
	other := t.TempDir()
	r := NewPathResolver(PathResolverConfig{WorkspaceRoot: ws})
	dir, name := r.SourceRoot(filepath.Join(ws, "dir", "file.bzl"))
	if dir != ws || name != filepath.Join("dir", "file.bzl") {
		t.Fatalf("source root = %q, %q", dir, name)
	}
	for _, p := range []string{filepath.Join(other, "file.bzl"), "<builtin>", "relative.bzl"} {
		if root, name := r.SourceRoot(p); root != "" || name != "" {
			t.Errorf("unauthorized %q = %q, %q", p, root, name)
		}
	}
}

func TestPreparedObservationsConcurrentCommit(t *testing.T) {
	base := t.TempDir()
	makeOutputTree(t, base, "pkg")
	r := NewPathResolver(PathResolverConfig{})
	path := filepath.Join(base, "external", "pkg", "file.bzl")
	a, ok := r.PrepareObservation(path)
	if !ok {
		t.Fatal("first preparation failed")
	}
	b, ok := r.PrepareObservation(path)
	if !ok {
		t.Fatal("second preparation failed")
	}
	start := make(chan struct{})
	results := make(chan bool, 2)
	for _, o := range []*SourceMappingObservation{a, b} {
		go func() { <-start; _, accepted := o.Commit(); results <- accepted }()
	}
	close(start)
	first, second := <-results, <-results
	if first == second {
		t.Fatalf("expected exactly one accepted commit, got %v and %v", first, second)
	}
	if got, provisional := r.OutputBase(); got != base || provisional {
		t.Fatalf("base = %q, %v", got, provisional)
	}
}

func TestPreparedPreviewResolvesAuthorizedExternalSource(t *testing.T) {
	ws := t.TempDir()
	base := t.TempDir()
	repo := filepath.Join(ws, "dep")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{filepath.Join(base, "execroot"), filepath.Join(base, "external")} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(repo, filepath.Join(base, "external", "pkg")); err != nil {
		t.Fatal(err)
	}
	r := NewPathResolver(PathResolverConfig{WorkspaceRoot: ws})
	path := filepath.Join(base, "external", "pkg", "file.bzl")
	observation, ok := r.PrepareObservation(path)
	if !ok {
		t.Fatal("preparation failed")
	}
	root, name := observation.Preview().SourceRoot(path)
	if root != ws || name != filepath.Join("dep", "file.bzl") {
		t.Fatalf("preview source = %q, %q", root, name)
	}
	if root, _ := r.SourceRoot(path); root != "" {
		t.Fatalf("preview changed original resolver: %q", root)
	}
}

func TestConfirmationPublishesPreviewedRepositories(t *testing.T) {
	base := evalSymlinksBestEffort(t.TempDir())
	ws := evalSymlinksBestEffort(t.TempDir())
	alias := filepath.Join(t.TempDir(), "output")
	if err := os.Symlink(base, alias); err != nil {
		t.Fatal(err)
	}
	makeOutputTree(t, base, "unrelated")
	dep := filepath.Join(ws, "dep")
	if err := os.Mkdir(dep, 0o700); err != nil {
		t.Fatal(err)
	}
	r := NewPathResolver(PathResolverConfig{WorkspaceRoot: ws, OutputBase: alias, OutputBaseProvisional: true})
	if err := os.Symlink(dep, filepath.Join(base, "external", "pkg")); err != nil {
		t.Fatal(err)
	}
	server := filepath.Join(base, "external", "pkg", "file.bzl")
	local := filepath.Join(dep, "file.bzl")
	o, ok := r.PrepareObservation(server)
	if !ok {
		t.Fatal("expected an observation")
	}
	preview := o.Preview()
	if root, rel := preview.SourceRoot(server); root != ws || rel != "dep/file.bzl" {
		t.Fatalf("preview root = %q, relative = %q", root, rel)
	}
	if root, _ := r.SourceRoot(server); root != "" {
		t.Fatal("preview published before confirmation")
	}
	if changed, accepted := o.Commit(); changed || !accepted {
		t.Fatalf("confirmation = (%v, %v)", changed, accepted)
	}
	if root, rel := r.SourceRoot(server); root != ws || rel != "dep/file.bzl" {
		t.Errorf("published root = %q, relative = %q", root, rel)
	}
	if base, provisional := r.OutputBase(); base != alias || provisional || o.OutputBase() != alias {
		t.Errorf("base = %q, provisional = %v, candidate = %q", base, provisional, o.OutputBase())
	}
	got := r.ToServerCandidates(local)
	if !slices.Equal(got, preview.ToServerCandidates(local)) || !slices.Contains(got, server) || !slices.Contains(got, filepath.Join(alias, "external", "pkg", "file.bzl")) {
		t.Errorf("candidate mismatch: committed %v, preview %v", got, preview.ToServerCandidates(local))
	}
}
