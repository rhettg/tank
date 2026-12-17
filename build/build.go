package build

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/rhettg/tank/internal/host"
	"github.com/rhettg/tank/project"
	"github.com/rhettg/tank/ui"
)

var runWithSpinner = ui.RunWithSpinner

// CacheDir returns the tank storage directory (/var/lib/tank).
func CacheDir() (string, error) {
	if dir := os.Getenv("TANK_CACHE_DIR"); dir != "" {
		return dir, nil
	}
	return host.DefaultDir, nil
}

// BaseImagePath returns the cache path for a base image URL.
func BaseImagePath(url string) (string, error) {
	cacheDir, err := CacheDir()
	if err != nil {
		return "", err
	}
	basename := filepath.Base(url)
	return filepath.Join(cacheDir, "images", basename), nil
}

// BaseImageCached returns true if the base image for the given URL exists in cache.
func BaseImageCached(url string) bool {
	cachePath, err := BaseImagePath(url)
	if err != nil {
		return false
	}

	_, err = os.Stat(cachePath)
	return err == nil
}

// DownloadBaseImage downloads the base image if not already cached.
// Progress is written to the provided writer.
// Returns the path to the cached image.
func DownloadBaseImage(url string, progress io.Writer) (string, error) {
	destPath, err := BaseImagePath(url)
	if err != nil {
		return "", err
	}

	// Check if already cached
	if _, err := os.Stat(destPath); err == nil {
		ui.PrintStep(progress, "Using cached image")
		return destPath, nil
	}

	// Create cache directory
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return "", err
	}

	ui.PrintStep(progress, "%s", ui.MutedStyle.Render(url))

	// Download with progress
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download failed: %s", resp.Status)
	}

	// Write to temp file, then rename (atomic)
	tmpPath := destPath + ".tmp"
	out, err := os.Create(tmpPath)
	if err != nil {
		return "", err
	}

	// Copy with progress tracking
	_, err = copyWithProgress(out, resp.Body, resp.ContentLength, progress)
	out.Close()
	if err != nil {
		os.Remove(tmpPath)
		return "", err
	}

	// Rename to final path
	if err := os.Rename(tmpPath, destPath); err != nil {
		return "", err
	}

	ui.PrintStep(progress, "Saved to %s", ui.MutedStyle.Render(destPath))
	return destPath, nil
}

// copyWithProgress copies from src to dst, writing progress to w.
func copyWithProgress(dst io.Writer, src io.Reader, total int64, w io.Writer) (int64, error) {
	var written int64
	buf := make([]byte, 32*1024) // 32KB buffer

	prog := progress.New(
		progress.WithDefaultGradient(),
		progress.WithWidth(40),
		progress.WithoutPercentage(),
	)

	for {
		nr, readErr := src.Read(buf)
		if nr > 0 {
			nw, writeErr := dst.Write(buf[:nr])
			if nw > 0 {
				written += int64(nw)
				printProgress(w, prog, written, total)
			}
			if writeErr != nil {
				return written, writeErr
			}
			if nr != nw {
				return written, io.ErrShortWrite
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				fmt.Fprintln(w)
				return written, nil
			}
			return written, readErr
		}
	}
}

// printProgress writes the current download progress with a nice bar.
func printProgress(w io.Writer, prog progress.Model, written, total int64) {
	if total > 0 {
		pct := float64(written) / float64(total)
		bar := prog.ViewAs(pct)
		stats := fmt.Sprintf("%s / %s", formatBytes(written), formatBytes(total))
		fmt.Fprintf(w, "\r  %s %s", bar, ui.MutedStyle.Render(stats))
	} else {
		fmt.Fprintf(w, "\r  %s", ui.MutedStyle.Render(formatBytes(written)))
	}
}

// formatBytes formats bytes as human-readable string.
func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

// BuildImagePath returns the path where the build image should be stored.
func BuildImagePath(projectHash string) (string, error) {
	cacheDir, err := CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cacheDir, "builds", projectHash+".qcow2"), nil
}

// BuildImageExists returns true if a build image already exists for this project hash.
func BuildImageExists(projectHash string) bool {
	path, err := BuildImagePath(projectHash)
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

func removeStaleBuildTemp(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing stale build temp %s: %w", path, err)
	}
	return nil
}

func deepestUsableCachedStage(stages []project.BuildStage, progress io.Writer) int {
	resumeIdx := -1
	for i, stage := range stages {
		path, err := BuildImagePath(stage.Hash)
		if err != nil {
			return resumeIdx
		}

		if _, err := os.Stat(path); err != nil {
			if os.IsNotExist(err) {
				discardCachedBuildStages(stages[i+1:], progress)
				return resumeIdx
			}
			ui.PrintInfo(progress, "Ignoring cached stage %s: %v", ui.MutedStyle.Render(stage.Hash[:8]), err)
			return resumeIdx
		}

		if err := validateBuildImage(path); err != nil {
			ui.PrintInfo(progress, "Discarding invalid cached stage %s", ui.MutedStyle.Render(stage.Hash[:8]))
			ui.PrintInfo(progress, "%v", err)
			discardCachedBuildStages(stages[i:], progress)
			return resumeIdx
		}

		resumeIdx = i
	}
	return resumeIdx
}

func discardCachedBuildStages(stages []project.BuildStage, progress io.Writer) {
	for _, stage := range stages {
		path, err := BuildImagePath(stage.Hash)
		if err != nil {
			continue
		}
		if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
			ui.PrintInfo(progress, "Could not remove cached stage %s: %v", ui.MutedStyle.Render(stage.Hash[:8]), removeErr)
		}
	}
}

func validateBuildImage(path string) error {
	format, err := ImageFormat(path)
	if err != nil {
		return err
	}
	if format == "" {
		return fmt.Errorf("qemu-img info %s: missing image format", path)
	}
	return nil
}

// FinalBuildHash returns the hash that identifies the final build image.
// This is the hash of the last build stage in the chain.
func FinalBuildHash(p *project.Project) string {
	_, _, rootSize, _ := project.CollectVolumes(p.Layers)
	resolvedRootSize, _ := resolveRootSize(rootSize)
	stages := p.BuildChain(resolvedRootSize)
	return stages[len(stages)-1].Hash
}

// BuildOptions controls caching behavior for builds.
type BuildOptions struct {
	NoCache bool
	Verbose bool
}

// Build runs the full build pipeline: download base image, create build stages,
// apply layers incrementally. Returns the path to the final build image.
// Each layer produces a cached qcow2 overlay so that adding a new layer only
// requires applying that layer on top of the previous cached stage.
func Build(p *project.Project, progress io.Writer, opts BuildOptions) (string, error) {
	_, _, rootSize, _ := project.CollectVolumes(p.Layers)
	resolvedRootSize, err := resolveRootSize(rootSize)
	if err != nil {
		return "", err
	}
	stages := p.BuildChain(resolvedRootSize)
	finalHash := stages[len(stages)-1].Hash

	if opts.NoCache {
		ui.PrintInfo(progress, "Rebuilding without cache")
	}

	finalPath, err := BuildImagePath(finalHash)
	if err != nil {
		return "", err
	}

	// Find the deepest usable cached stage. Interrupted builds can leave partial
	// image files behind; validate the backing chain before trusting the cache.
	resumeIdx := -1
	if !opts.NoCache {
		resumeIdx = deepestUsableCachedStage(stages, progress)
		if resumeIdx == len(stages)-1 {
			if err := recordBuildArtifacts(p, stages, finalHash); err != nil {
				return "", fmt.Errorf("recording build metadata: %w", err)
			}
			ui.PrintSuccess(progress, "Build cached %s", ui.MutedStyle.Render(finalHash[:8]))
			if _, err := AutoPrune(progress); err != nil {
				ui.PrintInfo(progress, "Automatic prune failed: %v", err)
			}
			return finalPath, nil
		}
	}

	// Download base image
	ui.PrintInfo(progress, "Downloading base image")
	baseImagePath, err := DownloadBaseImage(p.Base, progress)
	if err != nil {
		return "", fmt.Errorf("downloading base image: %w", err)
	}
	fmt.Fprintln(progress)

	// Ensure builds directory exists
	if err := os.MkdirAll(filepath.Dir(finalPath), 0755); err != nil {
		return "", err
	}

	// Build the base stage if not cached
	baseStage := stages[0]
	if resumeIdx < 0 {
		basePath, err := BuildImagePath(baseStage.Hash)
		if err != nil {
			return "", err
		}
		ui.PrintInfo(progress, "Creating base stage %s", ui.MutedStyle.Render(baseStage.Hash[:8]))
		tmpPath := basePath + ".tmp"
		if err := removeStaleBuildTemp(tmpPath); err != nil {
			return "", err
		}

		src, err := os.Open(baseImagePath)
		if err != nil {
			return "", err
		}
		srcInfo, err := src.Stat()
		if err != nil {
			src.Close()
			return "", err
		}

		dst, err := os.Create(tmpPath)
		if err != nil {
			src.Close()
			return "", err
		}

		_, err = copyWithProgress(dst, src, srcInfo.Size(), progress)
		dst.Close()
		src.Close()
		if err != nil {
			os.Remove(tmpPath)
			return "", err
		}

		if resolvedRootSize != "" {
			ui.PrintStep(progress, "Resizing build image to %s", resolvedRootSize)
			cmd := exec.Command("qemu-img", "resize", tmpPath, resolvedRootSize)
			cmd.Stderr = progress
			if err := cmd.Run(); err != nil {
				os.Remove(tmpPath)
				return "", fmt.Errorf("resizing build image: %w", err)
			}

			applianceDir, err := EnsureGuestfsAppliance(progress)
			if err != nil {
				os.Remove(tmpPath)
				return "", err
			}

			if err := growRootFilesystem(tmpPath, applianceDir, progress); err != nil {
				os.Remove(tmpPath)
				return "", err
			}
		}

		applianceDir, err := EnsureGuestfsAppliance(progress)
		if err != nil {
			os.Remove(tmpPath)
			return "", err
		}

		if err := prepareImageForClones(tmpPath, applianceDir, progress, opts.Verbose); err != nil {
			os.Remove(tmpPath)
			return "", err
		}

		if err := os.Rename(tmpPath, basePath); err != nil {
			os.Remove(tmpPath)
			return "", err
		}
		resumeIdx = 0
	} else {
		ui.PrintSuccess(progress, "Cached up to stage %s", ui.MutedStyle.Render(stages[resumeIdx].Hash[:8]))
	}

	// Apply remaining layer stages as overlays
	if resumeIdx < len(stages)-1 {
		applianceDir, err := EnsureGuestfsAppliance(progress)
		if err != nil {
			return "", err
		}

		fmt.Fprintln(progress)
		ui.PrintInfo(progress, "Applying layers")

		for i := resumeIdx + 1; i < len(stages); i++ {
			stage := stages[i]
			prevPath, err := BuildImagePath(stages[i-1].Hash)
			if err != nil {
				return "", err
			}

			stagePath, err := BuildImagePath(stage.Hash)
			if err != nil {
				return "", err
			}

			tmpPath := stagePath + ".tmp"
			if err := removeStaleBuildTemp(tmpPath); err != nil {
				return "", err
			}
			if err := CreateOverlay(tmpPath, prevPath); err != nil {
				return "", fmt.Errorf("creating overlay for stage %s: %w", stage.Hash[:8], err)
			}

			// Apply this single layer
			if err := applyLayer(tmpPath, stage.Layer, applianceDir, progress, opts.Verbose); err != nil {
				os.Remove(tmpPath)
				return "", err
			}

			if err := prepareImageForClones(tmpPath, applianceDir, progress, opts.Verbose); err != nil {
				os.Remove(tmpPath)
				return "", err
			}

			if err := os.Rename(tmpPath, stagePath); err != nil {
				os.Remove(tmpPath)
				return "", err
			}
		}
	}

	if err := recordBuildArtifacts(p, stages, finalHash); err != nil {
		return "", fmt.Errorf("recording build metadata: %w", err)
	}
	if _, err := AutoPrune(progress); err != nil {
		ui.PrintInfo(progress, "Automatic prune failed: %v", err)
	}

	return finalPath, nil
}

// applyLayer applies a single layer to an image using virt-customize.
func applyLayer(imagePath string, layer *project.Layer, applianceDir string, progress io.Writer, verbose bool) error {
	args := []string{"-a", imagePath}

	if layer.HasFiles {
		filesDir := filepath.Join(layer.Path, "files")
		entries, err := os.ReadDir(filesDir)
		if err != nil {
			return fmt.Errorf("reading files dir for layer %s: %w", layer.Name, err)
		}
		for _, entry := range entries {
			src := filepath.Join(filesDir, entry.Name())
			args = append(args, "--copy-in", src+":/")
		}
	}

	if layer.HasScript {
		installArgs, err := buildInstallScriptArgs(layer)
		if err != nil {
			return fmt.Errorf("preparing install script for layer %s: %w", layer.Name, err)
		}
		args = append(args, installArgs...)
	}

	if layer.HasFirstboot {
		args = append(args, "--firstboot", filepath.Join(layer.Path, "firstboot"))
	}

	if len(args) <= 2 {
		return nil
	}

	cmd := exec.Command("virt-customize", args...)
	env, err := guestfsEnv(applianceDir)
	if err != nil {
		return err
	}
	cmd.Env = env

	if verbose {
		ui.PrintStep(progress, "Applying %s", ui.Bold.Render(layer.Name))
		cmd.Stdout = progress
		cmd.Stderr = progress
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("applying layer %s: %w", layer.Name, err)
		}
		return nil
	}

	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output

	message := fmt.Sprintf("Applying %s", ui.Bold.Render(layer.Name))
	if err := runWithSpinner(progress, message, cmd.Run); err != nil {
		if output.Len() > 0 {
			fmt.Fprint(progress, output.String())
			if !bytes.HasSuffix(output.Bytes(), []byte{'\n'}) {
				fmt.Fprintln(progress)
			}
		}
		return fmt.Errorf("applying layer %s: %w", layer.Name, err)
	}
	return nil
}

// prepareImageForClones removes persistent guest identity from the shared build
// base so every instance overlay generates its own identity on first boot.
func prepareImageForClones(imagePath string, applianceDir string, progress io.Writer, verbose bool) error {
	args := []string{
		"-a", imagePath,
		"--run-command", "truncate -s 0 /etc/machine-id || true",
		"--run-command", "rm -f /var/lib/dbus/machine-id && ln -s /etc/machine-id /var/lib/dbus/machine-id || true",
	}

	cmd := exec.Command("virt-customize", args...)
	env, err := guestfsEnv(applianceDir)
	if err != nil {
		return err
	}
	cmd.Env = env

	if verbose {
		ui.PrintStep(progress, "Preparing image for cloning")
		cmd.Stdout = progress
		cmd.Stderr = progress
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("preparing image for cloning: %w", err)
		}
		return nil
	}

	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output

	if err := runWithSpinner(progress, "Preparing image for cloning", cmd.Run); err != nil {
		if output.Len() > 0 {
			fmt.Fprint(progress, output.String())
			if !bytes.HasSuffix(output.Bytes(), []byte{'\n'}) {
				fmt.Fprintln(progress)
			}
		}
		return fmt.Errorf("preparing image for cloning: %w", err)
	}
	return nil
}

func buildInstallScriptArgs(layer *project.Layer) ([]string, error) {
	scriptPath := filepath.Join(layer.Path, "install")
	guestPath := "/tmp/install"

	hasShebang, err := hasScriptShebang(scriptPath)
	if err != nil {
		return nil, err
	}

	runCommand := shellJoin("/bin/sh", guestPath)
	if hasShebang {
		runCommand = "chmod +x " + shellQuote(guestPath) + " && exec " + shellQuote(guestPath)
	}

	return []string{
		"--copy-in", scriptPath + ":/tmp",
		"--run-command", runCommand,
	}, nil
}

func hasScriptShebang(scriptPath string) (bool, error) {
	content, err := os.ReadFile(scriptPath)
	if err != nil {
		return false, err
	}

	firstLine, _, _ := bytes.Cut(content, []byte{'\n'})
	line := strings.TrimSpace(string(firstLine))
	return strings.HasPrefix(line, "#!"), nil
}

func shellJoin(parts ...string) string {
	quoted := make([]string, 0, len(parts))
	for _, part := range parts {
		quoted = append(quoted, shellQuote(part))
	}
	return strings.Join(quoted, " ")
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// PrintPlan prints the build plan for dry-run output.
func PrintPlan(w io.Writer, p *project.Project) error {
	ui.PrintHeader(w, "Build Plan")
	fmt.Fprintf(w, "%s\n\n", ui.MutedStyle.Render(p.Root))

	// Base image section
	ui.PrintSection(w, "Base Image")
	fmt.Fprintf(w, "  %s %s\n", ui.SymbolDot, ui.MutedStyle.Render(p.Base))
	if BaseImageCached(p.Base) {
		fmt.Fprintf(w, "  %s cached\n", ui.SymbolSuccess)
	} else {
		fmt.Fprintf(w, "  %s would download\n", ui.SymbolInfo)
	}
	fmt.Fprintln(w)

	// Layers section
	ui.PrintSection(w, fmt.Sprintf("Layers (%d)", len(p.Layers)))
	for _, layer := range p.Layers {
		fmt.Fprintf(w, "  %s %s\n", ui.Bold.Render(layer.Name), ui.MutedStyle.Render(layer.ContentHash[:8]))

		// List files that would be copied
		if layer.HasFiles {
			files, err := listLayerFiles(layer.Path)
			if err != nil {
				return err
			}
			for _, f := range files {
				fmt.Fprintf(w, "      %s copy %s\n", ui.SymbolDot, ui.MutedStyle.Render(f))
			}
		}

		// Note if script would run
		if layer.HasScript {
			fmt.Fprintf(w, "      %s run %s\n", ui.SymbolDot, ui.Highlight.Render("install"))
		}

		// Note if firstboot script would run
		if layer.HasFirstboot {
			fmt.Fprintf(w, "      %s run %s (on first boot)\n", ui.SymbolDot, ui.Highlight.Render("firstboot"))
		}
	}
	fmt.Fprintln(w)

	// Cloud-init section
	if p.CloudInit != "" {
		ui.PrintSection(w, "Cloud-Init")
		fmt.Fprintf(w, "  %s inject cloud-init.yaml\n", ui.SymbolDot)
		fmt.Fprintln(w)
	}

	// Output section
	buildHash := FinalBuildHash(p)
	ui.PrintSection(w, "Output")
	fmt.Fprintf(w, "  %s hash %s\n", ui.SymbolDot, ui.Highlight.Render(buildHash[:8]))

	buildPath, err := BuildImagePath(buildHash)
	if err != nil {
		buildPath = "/var/lib/tank/builds/" + buildHash + ".qcow2"
	}
	fmt.Fprintf(w, "  %s path %s\n", ui.SymbolDot, ui.MutedStyle.Render(buildPath))

	if BuildImageExists(buildHash) {
		fmt.Fprintf(w, "  %s cached (skip build)\n", ui.SymbolSuccess)
	} else {
		fmt.Fprintf(w, "  %s would build\n", ui.SymbolInfo)
	}

	return nil
}

// listLayerFiles returns sorted list of files in a layer's files/ directory.
// Each path is relative to files/ and starts with /.
func listLayerFiles(layerPath string) ([]string, error) {
	filesPath := filepath.Join(layerPath, "files")
	var files []string

	err := filepath.WalkDir(filesPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			relPath, err := filepath.Rel(filesPath, path)
			if err != nil {
				return err
			}
			files = append(files, "/"+relPath)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Strings(files)
	return files, nil
}
