// Command releasepack creates and verifies a portable CLI archive.
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type provenance struct {
	Artifact       string `json:"artifact"`
	SourceRevision string `json:"source_revision"`
	TargetOS       string `json:"target_os"`
	TargetArch     string `json:"target_arch"`
	GoVersion      string `json:"go_version"`
	Signed         bool   `json:"signed"`
	Notarized      bool   `json:"notarized"`
}

func main() {
	binary := flag.String("binary", "", "built CLI binary")
	output := flag.String("output", "", "output directory")
	revision := flag.String("revision", "", "full source revision")
	version := flag.String("version", "0.0.0-dev", "release version")
	targetOS := flag.String("target-os", runtime.GOOS, "artifact target operating system")
	targetArch := flag.String("target-arch", runtime.GOARCH, "artifact target architecture")
	smoke := flag.Bool("smoke", true, "execute extracted binary in a Unicode/spaced path")
	flag.Parse()
	if err := packageBinary(*binary, *output, *revision, *version, *targetOS, *targetArch, *smoke); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func packageBinary(binary, output, revision, version, targetOS, targetArch string, smoke bool) error {
	if binary == "" || output == "" || revision == "" || version == "" || targetOS == "" || targetArch == "" {
		return errors.New("binary, output, revision, version, target OS, and target architecture are required")
	}
	if strings.ContainsAny(version, `/\`) || strings.ContainsAny(revision, "\r\n") {
		return errors.New("version or revision contains invalid characters")
	}
	if smoke && (targetOS != runtime.GOOS || targetArch != runtime.GOARCH) {
		return errors.New("cannot execute a cross-compiled artifact for a packaging smoke test")
	}
	info, err := os.Stat(binary)
	if err != nil {
		return fmt.Errorf("stat binary: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("binary must be a regular file")
	}
	if err := os.MkdirAll(output, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	binaryName := "altruforge"
	if targetOS == "windows" {
		binaryName += ".exe"
	}
	archiveName := fmt.Sprintf("altruforge_%s_%s_%s.zip", version, targetOS, targetArch)
	archivePath := filepath.Join(output, archiveName)
	file, err := os.Create(archivePath)
	if err != nil {
		return fmt.Errorf("create archive: %w", err)
	}
	zw := zip.NewWriter(file)
	if err := addFile(zw, binaryName, binary, 0o755); err != nil {
		_ = zw.Close()
		_ = file.Close()
		return err
	}
	install := []byte("Altruforge CLI installation\n\n" +
		"Extract this archive and run altruforge --help to verify it.\n" +
		"Move the executable to a directory on PATH to install it for your user.\n" +
		"This artifact is unsigned and has not been notarized.\n")
	if err := addBytes(zw, "INSTALL.txt", install, 0o644); err != nil {
		_ = zw.Close()
		_ = file.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		_ = file.Close()
		return fmt.Errorf("finish archive: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close archive: %w", err)
	}

	digest, err := checksum(archivePath)
	if err != nil {
		return err
	}
	if err := os.WriteFile(archivePath+".sha256", []byte(digest+"  "+archiveName+"\n"), 0o644); err != nil {
		return fmt.Errorf("write checksum: %w", err)
	}
	data, err := json.MarshalIndent(provenance{
		Artifact: archiveName, SourceRevision: revision, TargetOS: targetOS,
		TargetArch: targetArch, GoVersion: runtime.Version(), Signed: false,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode provenance: %w", err)
	}
	if err := os.WriteFile(archivePath+".provenance.json", append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write provenance: %w", err)
	}
	if smoke {
		return smokeArchive(archivePath, binaryName)
	}
	return nil
}

func smokeArchive(archivePath, binaryName string) error {
	root, err := os.MkdirTemp("", "Altruforge résumé packaging smoke ")
	if err != nil {
		return fmt.Errorf("create Unicode/spaced smoke path: %w", err)
	}
	defer os.RemoveAll(root)
	unpacked := filepath.Join(root, "unpacked")
	if err := os.MkdirAll(unpacked, 0o755); err != nil {
		return fmt.Errorf("create extraction directory: %w", err)
	}
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open generated archive: %w", err)
	}
	defer archive.Close()
	for _, entry := range archive.File {
		if filepath.IsAbs(entry.Name) || strings.Contains(entry.Name, "..") {
			return fmt.Errorf("unsafe archive entry %q", entry.Name)
		}
		target := filepath.Join(unpacked, filepath.FromSlash(entry.Name))
		if !strings.HasPrefix(target, unpacked+string(os.PathSeparator)) {
			return fmt.Errorf("archive entry escapes smoke directory: %q", entry.Name)
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		src, err := entry.Open()
		if err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if entry.Name == binaryName {
			mode = 0o755
		}
		dst, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		if err != nil {
			_ = src.Close()
			return err
		}
		_, copyErr := io.Copy(dst, src)
		closeErr := errors.Join(src.Close(), dst.Close())
		if err := errors.Join(copyErr, closeErr); err != nil {
			return fmt.Errorf("extract %s: %w", entry.Name, err)
		}
	}
	installDir := filepath.Join(root, "Installed résumé tool")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return fmt.Errorf("create simulated per-user install directory: %w", err)
	}
	binaryPath := filepath.Join(installDir, binaryName)
	if err := copyFile(filepath.Join(unpacked, binaryName), binaryPath, 0o755); err != nil {
		return fmt.Errorf("install extracted CLI: %w", err)
	}
	cmd := exec.Command(binaryPath, "--help")
	cmd.Dir = installDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("packaged CLI smoke failed: %w: %s", err, out)
	}
	if !strings.Contains(string(out), "altruforge") {
		return fmt.Errorf("packaged CLI help did not identify altruforge: %s", out)
	}
	return nil
}

func copyFile(source, target string, mode os.FileMode) error {
	src, err := os.Open(source)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(dst, src)
	return errors.Join(copyErr, dst.Close())
}

func addFile(zw *zip.Writer, name, path string, mode os.FileMode) error {
	data, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open binary: %w", err)
	}
	defer data.Close()
	header := &zip.FileHeader{Name: name, Method: zip.Deflate}
	header.SetMode(mode)
	dst, err := zw.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("add binary to archive: %w", err)
	}
	if _, err := io.Copy(dst, data); err != nil {
		return fmt.Errorf("copy binary into archive: %w", err)
	}
	return nil
}

func addBytes(zw *zip.Writer, name string, data []byte, mode os.FileMode) error {
	header := &zip.FileHeader{Name: name, Method: zip.Deflate}
	header.SetMode(mode)
	dst, err := zw.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = dst.Write(data)
	return err
}

func checksum(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
