package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/rhettg/tank/internal/host"
	"github.com/rhettg/tank/ui"
)

const guestfsApplianceBaseURL = "https://download.libguestfs.org/binaries/appliance"

// EnsureGuestfsAppliance ensures a usable libguestfs fixed appliance exists.
// Returns the appliance directory to use via LIBGUESTFS_PATH, or an empty
// string to fall back to supermin.
func EnsureGuestfsAppliance(progress io.Writer) (string, error) {
	version, err := host.GuestfsVersion(context.Background())
	if err != nil {
		return "", err
	}

	dir, err := CacheDir()
	if err != nil {
		return "", err
	}

	cacheDir := host.AppliancePath(dir, version)
	if host.HasAppliance(cacheDir) {
		ui.PrintStep(progress, "Guestfs appliance cached %s", ui.MutedStyle.Render(cacheDir))
		return cacheDir, nil
	}

	if systemDir := host.SystemAppliance(); systemDir != "" {
		ui.PrintStep(progress, "Guestfs appliance system %s", ui.MutedStyle.Render(systemDir))
		return systemDir, nil
	}

	if err := os.MkdirAll(filepath.Dir(cacheDir), 0755); err != nil {
		return "", fmt.Errorf("creating guestfs cache directory: %w", err)
	}

	if !host.KernelReadable() {
		ui.PrintStep(progress, "Host kernel unreadable; skipping local build and downloading prebuilt appliance")
		if err := downloadAppliance(version, cacheDir, progress); err != nil {
			return "", err
		}
		ui.PrintSuccess(progress, "Guestfs appliance downloaded %s", ui.MutedStyle.Render(cacheDir))
		return cacheDir, nil
	}

	ui.PrintStep(progress, "Guestfs appliance missing; attempting local build")

	if _, err := exec.LookPath("libguestfs-make-fixed-appliance"); err == nil {
		ui.PrintStep(progress, "Building guestfs appliance")
		if err := buildFixedAppliance(cacheDir, progress); err == nil {
			ui.PrintSuccess(progress, "Guestfs appliance built %s", ui.MutedStyle.Render(cacheDir))
			return cacheDir, nil
		}
		ui.PrintStep(progress, "Failed to build guestfs appliance, falling back to prebuilt download")
	} else {
		ui.PrintStep(progress, "libguestfs-make-fixed-appliance not available, falling back to prebuilt download")
	}

	ui.PrintStep(progress, "Downloading guestfs appliance")
	if err := downloadAppliance(version, cacheDir, progress); err != nil {
		ui.PrintStep(progress, "Download failed (%v); falling back to supermin appliance", err)
		return "", nil
	}
	ui.PrintSuccess(progress, "Guestfs appliance downloaded %s", ui.MutedStyle.Render(cacheDir))
	return cacheDir, nil
}

func buildFixedAppliance(dir string, progress io.Writer) error {
	// The helper copies libguestfs's supermin cache, which can predate
	// installation of optional tools such as sgdisk.
	cache, err := os.MkdirTemp(filepath.Dir(dir), ".supermin-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(cache)

	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	cmd := exec.Command("libguestfs-make-fixed-appliance", dir)
	cmd.Env = append(os.Environ(), "LIBGUESTFS_CACHEDIR="+cache)
	cmd.Stdout = progress
	cmd.Stderr = progress
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("libguestfs-make-fixed-appliance: %w", err)
	}
	if !host.HasAppliance(dir) {
		return errors.New("fixed appliance missing expected files")
	}
	return nil
}

func downloadAppliance(version string, destDir string, progress io.Writer) error {
	versions := applianceVersions(version)
	if len(versions) == 0 {
		return fmt.Errorf("cannot derive appliance version from %q", version)
	}

	var lastErr error
	for _, candidate := range versions {
		err := downloadApplianceVersion(candidate, destDir, progress)
		if err == nil {
			return nil
		}
		if errors.Is(err, errApplianceNotFound) {
			lastErr = err
			continue
		}
		return err
	}
	if lastErr != nil {
		return lastErr
	}
	return fmt.Errorf("unable to download guestfs appliance")
}

var errApplianceNotFound = errors.New("appliance not found")

func downloadApplianceVersion(version string, destDir string, progress io.Writer) error {
	if err := os.RemoveAll(destDir); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destDir), 0755); err != nil {
		return err
	}

	tarball := fmt.Sprintf("appliance-%s.tar.xz", version)
	url := fmt.Sprintf("%s/%s", guestfsApplianceBaseURL, tarball)

	resp, err := http.Get(url)
	if err != nil {
		return fmt.Errorf("downloading guestfs appliance: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%w: %s", errApplianceNotFound, url)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed: %s", resp.Status)
	}

	tmpTar := destDir + ".tar.xz"
	out, err := os.Create(tmpTar)
	if err != nil {
		return err
	}
	_, err = copyWithProgress(out, resp.Body, resp.ContentLength, progress)
	out.Close()
	if err != nil {
		os.Remove(tmpTar)
		return err
	}

	tmpDir := destDir + ".tmp"
	if err := os.RemoveAll(tmpDir); err != nil {
		os.Remove(tmpTar)
		return err
	}
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		os.Remove(tmpTar)
		return err
	}

	cmd := exec.Command("tar", "-xJf", tmpTar, "-C", tmpDir)
	cmd.Stdout = progress
	cmd.Stderr = progress
	if err := cmd.Run(); err != nil {
		os.Remove(tmpTar)
		os.RemoveAll(tmpDir)
		return fmt.Errorf("extracting guestfs appliance: %w", err)
	}

	extracted := filepath.Join(tmpDir, "appliance")
	if !host.HasAppliance(extracted) {
		os.Remove(tmpTar)
		os.RemoveAll(tmpDir)
		return errors.New("downloaded appliance missing expected files")
	}

	if err := os.RemoveAll(destDir); err != nil {
		os.Remove(tmpTar)
		os.RemoveAll(tmpDir)
		return err
	}
	if err := os.Rename(extracted, destDir); err != nil {
		os.Remove(tmpTar)
		os.RemoveAll(tmpDir)
		return err
	}

	os.Remove(tmpTar)
	os.RemoveAll(tmpDir)
	return nil
}

func applianceVersions(version string) []string {
	parts := strings.Split(version, ".")
	if len(parts) < 2 {
		return nil
	}
	major := parts[0]
	minor := parts[1]
	var versions []string
	versions = append(versions, fmt.Sprintf("%s.%s.%s", major, minor, "0"))
	if len(parts) >= 3 {
		versions = append(versions, fmt.Sprintf("%s.%s.%s", major, minor, parts[2]))
	}
	versions = append(versions, fmt.Sprintf("%s.%s", major, minor))
	versions = uniqueStrings(versions)
	return versions
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	var out []string
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}
