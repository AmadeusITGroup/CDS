package command

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestRewriteKubeconfigServer(t *testing.T) {
	in := `apiVersion: v1
kind: Config
clusters:
- name: kind-cds-kind
  cluster:
    server: https://127.0.0.1:33505
    certificate-authority-data: Zm9v
contexts:
- name: kind-cds-kind
  context:
    cluster: kind-cds-kind
`
	out, err := rewriteKubeconfigServer(in, "10.0.0.5:6443")
	require.NoError(t, err)

	var doc map[string]interface{}
	require.NoError(t, yaml.Unmarshal(out, &doc))
	clusters := doc["clusters"].([]interface{})
	spec := clusters[0].(map[string]interface{})["cluster"].(map[string]interface{})
	assert.Equal(t, "https://10.0.0.5:6443", spec["server"])
	// CA data preserved
	assert.Equal(t, "Zm9v", spec["certificate-authority-data"])
}

func TestRewriteKubeconfigServerPreservesScheme(t *testing.T) {
	in := `clusters:
- cluster:
    server: http://1.2.3.4:8080
`
	out, err := rewriteKubeconfigServer(in, "localhost:9090")
	require.NoError(t, err)
	assert.Contains(t, string(out), "http://localhost:9090")
}

func TestRewriteKubeconfigServerErrorsWithoutClusters(t *testing.T) {
	_, err := rewriteKubeconfigServer("apiVersion: v1\nkind: Config\n", "x:1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no clusters")
}

func TestKubeconfigServerHostPort(t *testing.T) {
	in := `clusters:
- cluster:
    server: https://127.0.0.1:33505
`
	hp, err := kubeconfigServerHostPort(in)
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:33505", hp)
}

func TestKubeconfigServerHostPortNoClusters(t *testing.T) {
	_, err := kubeconfigServerHostPort("apiVersion: v1\n")
	require.Error(t, err)
}

func TestWriteKubeconfigKeepsOtherContexts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	prod := "apiVersion: v1\nkind: Config\ncurrent-context: prod\nclusters:\n- name: prod\n  cluster: {server: 'https://prod:6443'}\nusers:\n- name: prod-u\ncontexts:\n- name: prod\n  context: {cluster: prod, user: prod-u}\n"
	if err := os.WriteFile(path, []byte(prod), 0600); err != nil {
		t.Fatal(err)
	}
	kind := "apiVersion: v1\nkind: Config\ncurrent-context: kind-cds-kind\nclusters:\n- name: kind-cds-kind\n  cluster: {server: 'https://127.0.0.1:1'}\nusers:\n- name: kind-cds-kind\ncontexts:\n- name: kind-cds-kind\n  context: {cluster: kind-cds-kind, user: kind-cds-kind}\n"
	for i := 0; i < 2; i++ { // twice: must stay idempotent
		if err := writeKubeconfig(path, []byte(kind)); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(path)
	got := string(b)
	for _, want := range []string{"name: prod", "name: prod-u", "name: kind-cds-kind", "current-context: prod"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Count(got, "name: kind-cds-kind") != 3 {
		t.Errorf("kind entries duplicated:\n%s", got)
	}
}

// TestLocalKubeconfigPathMultiPath checks that a KUBECONFIG list resolves to
// its first entry, where kubectl writes new entries.
func TestLocalKubeconfigPathMultiPath(t *testing.T) {
	d := t.TempDir()
	first, second := filepath.Join(d, "config"), filepath.Join(d, "other")
	sep := string(os.PathListSeparator)
	for _, tc := range []struct{ env, want string }{
		{first, first},
		{first + sep + second, first},
		{sep + first + sep + second, first},
		{"rel/config" + sep + second, "rel/config"},
	} {
		t.Setenv("KUBECONFIG", tc.env)
		assert.Equal(t, tc.want, localKubeconfigPath(), "KUBECONFIG=%q", tc.env)
	}
	t.Setenv("KUBECONFIG", sep)
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, ".kube", "config"), localKubeconfigPath())
}

// TestWriteKubeconfigReplacesAtomically checks that the merged kubeconfig
// replaces the user's file with a rename, never by truncating it in place: a
// reader holding the old file still sees it whole, the mode is kept, a
// symlinked kubeconfig stays a symlink, and no temp file is left.
func TestWriteKubeconfigReplacesAtomically(t *testing.T) {
	d := t.TempDir()
	target := filepath.Join(d, "real-config")
	link := filepath.Join(d, "config")
	prod := "apiVersion: v1\nkind: Config\nclusters:\n- name: prod\n  cluster: {server: 'https://prod:6443'}\n"
	require.NoError(t, os.WriteFile(target, []byte(prod), 0600))
	require.NoError(t, os.Chmod(target, 0640))
	require.NoError(t, os.Symlink(target, link))

	old, err := os.Open(target)
	require.NoError(t, err)
	defer func() { _ = old.Close() }()

	kind := "apiVersion: v1\nkind: Config\nclusters:\n- name: kind-cds-kind\n  cluster: {server: 'https://127.0.0.1:1'}\n"
	require.NoError(t, writeKubeconfig(link, []byte(kind)))

	// the old file was not truncated or rewritten in place.
	b := make([]byte, len(prod)+1)
	n, _ := old.ReadAt(b, 0)
	assert.Equal(t, prod, string(b[:n]))

	fi, err := os.Lstat(link)
	require.NoError(t, err)
	assert.True(t, fi.Mode()&os.ModeSymlink != 0, "symlink replaced by a file")
	fi, err = os.Stat(target)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0640), fi.Mode().Perm())
	got, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Contains(t, string(got), "name: prod")
	assert.Contains(t, string(got), "name: kind-cds-kind")

	entries, err := os.ReadDir(d)
	require.NoError(t, err)
	assert.Len(t, entries, 2, "temp file left behind")
}

// TestWriteKubeconfigNewFileMode checks a new kubeconfig is created 0600.
func TestWriteKubeconfigNewFileMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".kube", "config")
	require.NoError(t, writeKubeconfig(path, []byte("apiVersion: v1\nkind: Config\n")))
	fi, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0600), fi.Mode().Perm())
}

// TestWriteKubeconfigTwoHosts checks that kind kubeconfigs from two hosts,
// which both name everything kind-cds-kind, are kept side by side once renamed
// for their host, and that writing one host again replaces only its own
// entries.
func TestWriteKubeconfigTwoHosts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	kind := func(server, cert string) []byte {
		return []byte("apiVersion: v1\nkind: Config\ncurrent-context: kind-cds-kind\nclusters:\n- name: kind-cds-kind\n  cluster: {server: '" + server + "'}\nusers:\n- name: kind-cds-kind\n  user: {client-certificate-data: " + cert + "}\ncontexts:\n- name: kind-cds-kind\n  context: {cluster: kind-cds-kind, user: kind-cds-kind}\n")
	}
	write := func(host, server, cert string) {
		data, err := renameKubeconfigEntries(kind(server, cert), hostKubeconfigName(host))
		require.NoError(t, err)
		require.NoError(t, writeKubeconfig(path, data))
	}
	write("host-a", "https://127.0.0.1:1", "QQ==")
	write("host-b", "https://127.0.0.1:2", "Qg==")
	write("host-b", "https://127.0.0.1:3", "Qw==") // again, e.g. another -l

	b, err := os.ReadFile(path)
	require.NoError(t, err)
	var doc struct {
		Current  string `yaml:"current-context"`
		Clusters []struct {
			Name    string
			Cluster struct{ Server string }
		}
		Users []struct {
			Name string
			User struct {
				Cert string `yaml:"client-certificate-data"`
			}
		}
		Contexts []struct {
			Name    string
			Context struct{ Cluster, User string }
		}
	}
	require.NoError(t, yaml.Unmarshal(b, &doc))
	assert.Equal(t, "cds-host-a", doc.Current, "current-context kept")
	require.Len(t, doc.Clusters, 2, string(b))
	require.Len(t, doc.Users, 2, string(b))
	require.Len(t, doc.Contexts, 2, string(b))
	for i, want := range []struct{ name, server, cert string }{
		{"cds-host-a", "https://127.0.0.1:1", "QQ=="},
		{"cds-host-b", "https://127.0.0.1:3", "Qw=="},
	} {
		assert.Equal(t, want.name, doc.Clusters[i].Name)
		assert.Equal(t, want.server, doc.Clusters[i].Cluster.Server)
		assert.Equal(t, want.name, doc.Users[i].Name)
		assert.Equal(t, want.cert, doc.Users[i].User.Cert)
		assert.Equal(t, want.name, doc.Contexts[i].Name)
		assert.Equal(t, want.name, doc.Contexts[i].Context.Cluster)
		assert.Equal(t, want.name, doc.Contexts[i].Context.User)
	}
	assert.NotContains(t, string(b), "kind-cds-kind")
}

// TestRenameKubeconfigEntriesSuffixesExtraEntries checks that a second entry of
// a kind gets its own name and that references follow it.
func TestRenameKubeconfigEntriesSuffixesExtraEntries(t *testing.T) {
	in := "current-context: b\nclusters:\n- name: a\n- name: b\ncontexts:\n- name: a\n  context: {cluster: a}\n- name: b\n  context: {cluster: b, user: other}\n"
	out, err := renameKubeconfigEntries([]byte(in), "cds-h")
	require.NoError(t, err)
	got := string(out)
	for _, want := range []string{"current-context: cds-h-2", "cluster: cds-h-2", "user: other"} {
		assert.Contains(t, got, want)
	}
}

// TestKindKubeconfigWriterWritesOnlyWhenRun checks project expose's kubeconfig
// step writes nothing until it runs (after the tunnel is up), then adds the
// named context and keeps the user's current-context.
func TestKindKubeconfigWriterWritesOnlyWhenRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	t.Setenv("KUBECONFIG", path)
	require.NoError(t, os.WriteFile(path, []byte("apiVersion: v1\nkind: Config\ncurrent-context: prod\ncontexts:\n- name: prod\n  context: {cluster: prod, user: prod}\n"), 0600))
	kind := []byte("apiVersion: v1\nkind: Config\ncurrent-context: kind-cds-kind\nclusters:\n- name: kind-cds-kind\n  cluster: {server: 'https://localhost:1337'}\nusers:\n- name: kind-cds-kind\n  user: {}\ncontexts:\n- name: kind-cds-kind\n  context: {cluster: kind-cds-kind, user: kind-cds-kind}\n")
	named, err := renameKubeconfigEntries(kind, hostKubeconfigName("h"))
	require.NoError(t, err)

	step := kindKubeconfigWriter(named, hostKubeconfigName("h"), "localhost:1337")
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(before), "cds-h", "nothing written before the step runs")

	require.NoError(t, step())
	var doc struct {
		Current  string `yaml:"current-context"`
		Contexts []struct{ Name string }
	}
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, yaml.Unmarshal(after, &doc))
	assert.Equal(t, "prod", doc.Current)
	var names []string
	for _, c := range doc.Contexts {
		names = append(names, c.Name)
	}
	assert.ElementsMatch(t, []string{"prod", "cds-h"}, names)
}

// TestWriteKubeconfigKeepsEffectiveContextAcrossList checks that with
// KUBECONFIG=first:second, where only second sets a current-context, writing
// the CDS entries into first does not set CDS as current: kubectl takes the
// first current-context set across the list, so that would replace the user's.
func TestWriteKubeconfigKeepsEffectiveContextAcrossList(t *testing.T) {
	kind := []byte("apiVersion: v1\nkind: Config\ncurrent-context: cds-h\nclusters:\n- name: cds-h\n  cluster: {server: 'https://localhost:1337'}\nusers:\n- name: cds-h\n  user: {}\ncontexts:\n- name: cds-h\n  context: {cluster: cds-h, user: cds-h}\n")
	second := "apiVersion: v1\nkind: Config\ncurrent-context: production\ncontexts:\n- name: production\n  context: {cluster: p, user: p}\n"
	for name, firstContent := range map[string]string{
		"first without current-context": "apiVersion: v1\nkind: Config\ncontexts:\n- name: dev\n  context: {cluster: d, user: d}\n",
		"first missing":                 "",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			first, secondPath := filepath.Join(dir, "first"), filepath.Join(dir, "second")
			if firstContent != "" {
				require.NoError(t, os.WriteFile(first, []byte(firstContent), 0600))
			}
			require.NoError(t, os.WriteFile(secondPath, []byte(second), 0600))
			t.Setenv("KUBECONFIG", first+string(os.PathListSeparator)+secondPath)

			require.NoError(t, writeKubeconfig(localKubeconfigPath(), kind))
			var doc struct {
				Current  string `yaml:"current-context"`
				Contexts []struct{ Name string }
			}
			got, err := os.ReadFile(first)
			require.NoError(t, err)
			require.NoError(t, yaml.Unmarshal(got, &doc))
			assert.Empty(t, doc.Current, "no current-context in first: second's production stays effective")
			var names []string
			for _, c := range doc.Contexts {
				names = append(names, c.Name)
			}
			assert.Contains(t, names, "cds-h", "CDS context still added")
			after, err := os.ReadFile(secondPath)
			require.NoError(t, err)
			assert.Equal(t, second, string(after), "second untouched")
		})
	}

	// A single file with no current-context still gets the CDS one.
	path := filepath.Join(t.TempDir(), "config")
	t.Setenv("KUBECONFIG", path)
	require.NoError(t, writeKubeconfig(path, kind))
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(got), "current-context: cds-h")
}
