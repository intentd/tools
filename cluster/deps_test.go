package cluster

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sha(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// A download is kept only when its SHA-256 is the published one: a bare
// digest (kubectl's .sha256) or "digest  file" (helm's and kind's
// .sha256sum), in any case.
func TestFetchVerified(t *testing.T) {
	bin := []byte("the binary")
	files := map[string]string{
		"/bin":           string(bin),
		"/bin.sha256":    sha(bin),
		"/bin.sha256sum": strings.ToUpper(sha(bin)) + "  bin\n",
		"/bin.bad":       sha([]byte("something else")),
		"/bin.empty":     "",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	for _, sum := range []string{"/bin.sha256", "/bin.sha256sum"} {
		got, err := fetchVerified(srv.URL+"/bin", srv.URL+sum)
		require.NoError(t, err, sum)
		assert.Equal(t, bin, got)
	}

	_, err := fetchVerified(srv.URL+"/bin", srv.URL+"/bin.bad")
	assert.ErrorContains(t, err, "checksum mismatch")
	_, err = fetchVerified(srv.URL+"/bin", srv.URL+"/bin.empty")
	assert.ErrorContains(t, err, "empty checksum")
	_, err = fetchVerified(srv.URL+"/bin", srv.URL+"/missing")
	assert.ErrorContains(t, err, "404")
}

// helm's binary is read out of its release archive by its path there.
func TestUntarFile(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range map[string]string{"linux-amd64/helm": "helm binary", "linux-amd64/README.md": "readme"} {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}))
		_, err := tw.Write([]byte(body))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())

	got, err := untarFile(buf.Bytes(), "linux-amd64/helm")
	require.NoError(t, err)
	assert.Equal(t, "helm binary", string(got))

	_, err = untarFile(buf.Bytes(), "darwin-arm64/helm")
	assert.ErrorContains(t, err, "no darwin-arm64/helm in the archive")
}

// A binary is written executable, in a directory made for it, with no
// temporary file left behind.
func TestWriteExecutable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bin", "kubectl")
	require.NoError(t, writeExecutable(path, []byte("x")))

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&0o100, "executable")
	assert.NoFileExists(t, path+".tmp")
}

// The install directory goes at the front of PATH, once.
func TestUseInstalledTools(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("PATH", "/usr/bin")
	dir := defaultBinDir()

	UseInstalledTools()
	UseInstalledTools()
	assert.Equal(t, dir+string(os.PathListSeparator)+"/usr/bin", os.Getenv("PATH"))
}
