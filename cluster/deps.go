package cluster

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/intentd/tools/command"
	"github.com/intentd/tools/term"
)

// DefaultHelmVersion is the helm EnsureDependencies installs when none is
// in PATH.
const DefaultHelmVersion = "v3.19.0"

// KubectlAvailable reports whether kubectl is present in PATH.
func KubectlAvailable() bool {
	_, err := exec.LookPath("kubectl")
	return err == nil
}

// HelmAvailable reports whether helm is present in PATH.
func HelmAvailable() bool {
	_, err := exec.LookPath("helm")
	return err == nil
}

// ClusterReachable reports whether kubectl can reach the cluster configured
// in the current kubeconfig. Times out after 5 seconds.
func ClusterReachable() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return command.Succeeds(ctx, command.Args("kubectl", "cluster-info", "--request-timeout=5s"))
}

// CheckContext reports whether the named context exists in the current kubeconfig.
func CheckContext(name string) bool {
	if name == "" {
		return false
	}

	return command.Succeeds(context.Background(), command.Args("kubectl", "config", "get-contexts", name, "-o", "name"))
}

// EnsureDependencies installs kubectl and helm if they are missing: for
// this machine's OS and architecture, checked against their published
// checksums, into the user's bin directory (UseInstalledTools), with no
// root. kubectl is the current stable release; helm DefaultHelmVersion.
func EnsureDependencies() error {
	UseInstalledTools()
	dir := defaultBinDir()
	if !KubectlAvailable() {
		spin := term.StartSpinner("  → Installing kubectl...")
		if err := installKubectl(dir); err != nil {
			spin.Failure()
			return fmt.Errorf("failed to install kubectl: %w", err)
		}
		spin.Success()
	}

	if !HelmAvailable() {
		spin := term.StartSpinner("  → Installing helm...")
		if err := installHelm(dir, DefaultHelmVersion); err != nil {
			spin.Failure()
			return fmt.Errorf("failed to install helm: %w", err)
		}
		spin.Success()
	}
	return nil
}

// UseInstalledTools puts the directory EnsureDependencies and kind install
// into at the front of this process's PATH, so what an earlier run
// installed is found by name. A caller runs it once, before running tools.
func UseInstalledTools() {
	dir := defaultBinDir()
	path := os.Getenv("PATH")
	for _, p := range filepath.SplitList(path) {
		if p == dir {
			return
		}
	}
	os.Setenv("PATH", dir+string(os.PathListSeparator)+path)
}

// exe is name as an executable's file name on this OS.
func exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// installKubectl downloads the stable kubectl into dir.
func installKubectl(dir string) error {
	version, err := fetchText("https://dl.k8s.io/release/stable.txt")
	if err != nil {
		return err
	}
	url := fmt.Sprintf("https://dl.k8s.io/release/%s/bin/%s/%s/%s", version, runtime.GOOS, runtime.GOARCH, exe("kubectl"))
	data, err := fetchVerified(url, url+".sha256")
	if err != nil {
		return err
	}
	return writeExecutable(filepath.Join(dir, exe("kubectl")), data)
}

// installHelm downloads helm version into dir, from its release archive.
func installHelm(dir, version string) error {
	platform := runtime.GOOS + "-" + runtime.GOARCH
	url := fmt.Sprintf("https://get.helm.sh/helm-%s-%s.tar.gz", version, platform)
	archive, err := fetchVerified(url, url+".sha256sum")
	if err != nil {
		return err
	}
	data, err := untarFile(archive, platform+"/"+exe("helm"))
	if err != nil {
		return fmt.Errorf("%s: %w", url, err)
	}
	return writeExecutable(filepath.Join(dir, exe("helm")), data)
}

// fetchText is the trimmed body of url.
func fetchText(url string) (string, error) {
	data, err := fetch(url)
	return strings.TrimSpace(string(data)), err
}

// fetch is the body of url, an error unless it answers 200.
func fetch(url string) ([]byte, error) {
	resp, err := http.Get(url) //nolint:gosec // fixed release hosts
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// fetchVerified is the body of url, whose SHA-256 must equal the first
// field of the file at sumURL.
func fetchVerified(url, sumURL string) ([]byte, error) {
	sum, err := fetchText(sumURL)
	if err != nil {
		return nil, err
	}
	data, err := fetch(url)
	if err != nil {
		return nil, err
	}
	return data, verifySHA256(data, sum, url)
}

// verifySHA256 checks data against sum, a checksum file's text: its first
// field is the hex digest.
func verifySHA256(data []byte, sum, what string) error {
	fields := strings.Fields(sum)
	if len(fields) == 0 {
		return fmt.Errorf("%s: empty checksum", what)
	}
	got := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(got[:]), fields[0]) {
		return fmt.Errorf("%s: checksum mismatch", what)
	}
	return nil
}

// untarFile is the file at name in a gzipped tar archive.
func untarFile(archive []byte, name string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("no %s in the archive", name)
		}
		if err != nil {
			return nil, err
		}
		if h.Name == name {
			return io.ReadAll(tr)
		}
	}
}

// writeExecutable writes data to path, executable, through a temporary
// file, so a failed write never leaves half a binary.
func writeExecutable(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}
