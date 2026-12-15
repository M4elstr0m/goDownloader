// Package vault encrypts and decrypts files and folders with a password using the age format
// (scrypt key derivation, ChaCha20-Poly1305 in 64 KiB chunks), so results open with the standard age tool.
package vault

import (
	"archive/tar"
	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"filippo.io/age"
)

const (
	Extension     = ".age"
	ArchiveSuffix = ".tar.age"
	MinPassword   = 8
)

var (
	ErrShortPassword = fmt.Errorf("the password needs at least %d characters", MinPassword)
	ErrWrongPassword = errors.New("wrong password, or the file is not encrypted with a password")
)

func CheckPassword(p string) error {
	if len([]rune(p)) < MinPassword {
		return ErrShortPassword
	}
	return nil
}

func Sanitized(name string) string {
	r := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	name = strings.TrimSpace(r.Replace(name))
	if name == "" || name == "." || name == ".." {
		return "archive"
	}
	return name
}

func IsEncrypted(name string) bool { return strings.HasSuffix(strings.ToLower(name), Extension) }
func IsArchive(name string) bool   { return strings.HasSuffix(strings.ToLower(name), ArchiveSuffix) }

func writeAtomic(dst string, fill func(w io.Writer) (hash []byte, err error)) (hash []byte, err error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return nil, err
	}
	tmp := dst + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(tmp)
		}
	}()
	if hash, err = fill(f); err != nil {
		return nil, err
	}
	if err = f.Sync(); err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	if err = os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	return hash, nil
}

func encryptStream(dst io.Writer, password string, fill func(w io.Writer) error) error {
	rec, err := age.NewScryptRecipient(password)
	if err != nil {
		return err
	}
	w, err := age.Encrypt(dst, rec)
	if err != nil {
		return err
	}
	if err := fill(w); err != nil {
		return err
	}
	return w.Close()
}

func hashingReader(r io.Reader, h io.Writer) io.Reader { return io.TeeReader(r, h) }

// EncryptFile writes src encrypted to dst, checks that dst decrypts back to the same bytes, and leaves src alone.
func EncryptFile(src, dst, password string) error {
	if err := CheckPassword(password); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	sum := sha256.New()
	_, err = writeAtomic(dst, func(w io.Writer) ([]byte, error) {
		return nil, encryptStream(w, password, func(ew io.Writer) error {
			_, err := io.Copy(ew, hashingReader(in, sum))
			return err
		})
	})
	if err != nil {
		return err
	}
	if err := verify(dst, password, sum.Sum(nil)); err != nil {
		os.Remove(dst)
		return err
	}
	return nil
}

func verify(encrypted, password string, want []byte) error {
	f, err := os.Open(encrypted)
	if err != nil {
		return err
	}
	defer f.Close()
	id, err := age.NewScryptIdentity(password)
	if err != nil {
		return err
	}
	r, err := age.Decrypt(f, id)
	if err != nil {
		return fmt.Errorf("the encrypted file did not verify: %w", err)
	}
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return fmt.Errorf("the encrypted file did not verify: %w", err)
	}
	if string(h.Sum(nil)) != string(want) {
		return errors.New("the encrypted file did not verify: contents differ")
	}
	return nil
}

func DecryptFile(src, dst, password string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	id, err := age.NewScryptIdentity(password)
	if err != nil {
		return err
	}
	r, err := age.Decrypt(in, id)
	if err != nil {
		var nm *age.NoIdentityMatchError
		if errors.As(err, &nm) {
			return ErrWrongPassword
		}
		return err
	}
	_, err = writeAtomic(dst, func(w io.Writer) ([]byte, error) {
		_, err := io.Copy(w, r)
		return nil, err
	})
	return err
}

// EncryptFolder packs every file under dir into one tar stream, encrypts it to dst and verifies it.
// The tar holds paths relative to dir, so the folder name and every file name are hidden inside.
func EncryptFolder(dir, dst, password string) error {
	return encryptTar(dst, password, func(w io.Writer) error { return tarFolder(w, dir, dst) })
}

// EncryptFiles does the same for the listed files only, stored under their path relative to root.
func EncryptFiles(root string, files []string, dst, password string) error {
	return encryptTar(dst, password, func(w io.Writer) error { return tarFiles(w, root, files) })
}

func encryptTar(dst, password string, pack func(w io.Writer) error) error {
	if err := CheckPassword(password); err != nil {
		return err
	}
	sum := sha256.New()
	_, err := writeAtomic(dst, func(w io.Writer) ([]byte, error) {
		return nil, encryptStream(w, password, func(ew io.Writer) error {
			return pack(io.MultiWriter(ew, sum))
		})
	})
	if err != nil {
		return err
	}
	if err := verify(dst, password, sum.Sum(nil)); err != nil {
		os.Remove(dst)
		return err
	}
	return nil
}

func addToTar(tw *tar.Writer, root, prefix, p string, info fs.FileInfo) error {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return err
	}
	h, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	h.Name = filepath.ToSlash(rel)
	if prefix != "" {
		h.Name = prefix + "/" + h.Name
	}
	if info.IsDir() {
		h.Name += "/"
	}
	h.Uid, h.Gid, h.Uname, h.Gname = 0, 0, "", ""
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	if info.IsDir() {
		return nil
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(tw, f)
	return err
}

func tarFiles(w io.Writer, root string, files []string) error {
	return tarFilesPrefixed(w, root, "", files)
}

func tarFilesPrefixed(w io.Writer, root, prefix string, files []string) error {
	tw := tar.NewWriter(w)
	for _, p := range files {
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if err := addToTar(tw, root, prefix, p, info); err != nil {
			return err
		}
	}
	return tw.Close()
}

func tarFolder(w io.Writer, dir, skip string) error {
	tw := tar.NewWriter(w)
	skip = filepath.Clean(skip)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dir || filepath.Clean(p) == skip || filepath.Clean(p) == skip+".part" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() && !info.IsDir() {
			return nil
		}
		return addToTar(tw, dir, "", p, info)
	})
	if err != nil {
		return err
	}
	return tw.Close()
}

// DecryptFolder opens a .tar.age made by EncryptFolder into outDir, refusing any path that would leave it.
func DecryptFolder(src, outDir, password string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	id, err := age.NewScryptIdentity(password)
	if err != nil {
		return err
	}
	r, err := age.Decrypt(in, id)
	if err != nil {
		var nm *age.NoIdentityMatchError
		if errors.As(err, &nm) {
			return ErrWrongPassword
		}
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	root, err := filepath.Abs(outDir)
	if err != nil {
		return err
	}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		clean := path.Clean(strings.TrimPrefix(h.Name, "/"))
		if clean == "." || strings.HasPrefix(clean, "../") || clean == ".." || filepath.IsAbs(filepath.FromSlash(clean)) {
			return fmt.Errorf("unsafe path in the archive: %q", h.Name)
		}
		target := filepath.Join(root, filepath.FromSlash(clean))
		if !strings.HasPrefix(target, root+string(filepath.Separator)) {
			return fmt.Errorf("unsafe path in the archive: %q", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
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

// EncryptNamed packs one file with its own name into an encrypted archive, so the real name is hidden and comes back on decryption.
func EncryptNamed(src, dst, password string) error {
	return encryptTar(dst, password, func(w io.Writer) error {
		return tarFilesPrefixed(w, filepath.Dir(src), "", []string{src})
	})
}

// EncryptBundle packs the files below root into one encrypted archive, all inside a folder called folder.
func EncryptBundle(root string, files []string, folder, dst, password string) error {
	return encryptTar(dst, password, func(w io.Writer) error {
		return tarFilesPrefixed(w, root, Sanitized(folder), files)
	})
}

// DecryptTo opens an encrypted file into outDir: archives made by this program are unpacked (restoring the names
// they were made with), any other age file is written as one file named like the encrypted one without ".age".
// It returns the top level paths it created and refuses to overwrite anything.
func DecryptTo(src, outDir, password string) ([]string, error) {
	in, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	id, err := age.NewScryptIdentity(password)
	if err != nil {
		return nil, err
	}
	r, err := age.Decrypt(in, id)
	if err != nil {
		var nm *age.NoIdentityMatchError
		if errors.As(err, &nm) {
			return nil, ErrWrongPassword
		}
		return nil, err
	}
	br := bufio.NewReaderSize(r, 1024)
	head, _ := br.Peek(512)
	if len(head) >= 262 && string(head[257:262]) == "ustar" {
		return untar(br, outDir)
	}
	name := strings.TrimSuffix(filepath.Base(src), Extension)
	if name == filepath.Base(src) || name == "" {
		name = filepath.Base(src) + ".decrypted"
	}
	dst := filepath.Join(outDir, name)
	if _, err := os.Lstat(dst); err == nil {
		return nil, fmt.Errorf("%s already exists, move it away first", filepath.Base(dst))
	}
	if _, err := writeAtomic(dst, func(w io.Writer) ([]byte, error) {
		_, err := io.Copy(w, br)
		return nil, err
	}); err != nil {
		return nil, err
	}
	return []string{dst}, nil
}

func untar(r io.Reader, outDir string) ([]string, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	root, err := filepath.Abs(outDir)
	if err != nil {
		return nil, err
	}
	var tops []string
	seen := map[string]bool{}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return tops, nil
		}
		if err != nil {
			return tops, err
		}
		clean := path.Clean(strings.TrimPrefix(h.Name, "/"))
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || filepath.IsAbs(filepath.FromSlash(clean)) {
			return tops, fmt.Errorf("unsafe path in the archive: %q", h.Name)
		}
		target := filepath.Join(root, filepath.FromSlash(clean))
		if !strings.HasPrefix(target, root+string(filepath.Separator)) {
			return tops, fmt.Errorf("unsafe path in the archive: %q", h.Name)
		}
		top := filepath.Join(root, strings.SplitN(clean, "/", 2)[0])
		if !seen[top] {
			if _, err := os.Lstat(top); err == nil {
				return tops, fmt.Errorf("%s already exists, move it away first", filepath.Base(top))
			}
			seen[top] = true
			tops = append(tops, top)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return tops, err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return tops, err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
			if err != nil {
				return tops, err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return tops, err
			}
			if err := f.Close(); err != nil {
				return tops, err
			}
		}
	}
}
