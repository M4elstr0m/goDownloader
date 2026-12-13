package extract

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
)

const (
	maxFiles = 200_000
	maxBytes = 200 << 30
)

var (
	ErrPassword    = errors.New("the archive is encrypted and the password is missing or wrong (or the archive is damaged)")
	ErrUnsupported = errors.New("unsupported archive type")

	partRar = regexp.MustCompile(`(?i)\.part0*(\d+)\.rar$`)
	oldRar  = regexp.MustCompile(`(?i)\.r\d{2,3}$`)
)

type Kind string

const (
	Zip   Kind = "zip"
	Tar   Kind = "tar"
	TarGz Kind = "tar.gz"
	TarBz Kind = "tar.bz2"
	Rar   Kind = "rar"
	Sev   Kind = "7z"
)

func KindOf(name string) (Kind, bool) {
	l := strings.ToLower(name)
	switch {
	case strings.HasSuffix(l, ".tar.gz"), strings.HasSuffix(l, ".tgz"):
		return TarGz, true
	case strings.HasSuffix(l, ".tar.bz2"), strings.HasSuffix(l, ".tbz2"), strings.HasSuffix(l, ".tbz"):
		return TarBz, true
	case strings.HasSuffix(l, ".tar"):
		return Tar, true
	case strings.HasSuffix(l, ".zip"):
		return Zip, true
	case strings.HasSuffix(l, ".rar"):
		return Rar, true
	case strings.HasSuffix(l, ".7z"):
		return Sev, true
	}
	return "", false
}

func IsFirstVolume(name string) bool {
	if m := partRar.FindStringSubmatch(name); m != nil {
		return m[1] == "1"
	}
	return !oldRar.MatchString(name)
}

func BaseName(name string) string {
	if m := partRar.FindStringIndex(name); m != nil {
		return name[:m[0]]
	}
	l := strings.ToLower(name)
	for _, suf := range []string{".tar.gz", ".tar.bz2", ".tgz", ".tbz2", ".tbz", ".tar", ".zip", ".rar", ".7z"} {
		if strings.HasSuffix(l, suf) {
			return name[:len(name)-len(suf)]
		}
	}
	return name
}

type limiter struct {
	files int
	bytes int64
}

func (l *limiter) file() error {
	l.files++
	if l.files > maxFiles {
		return errors.New("the archive has too many files, refusing to extract")
	}
	return nil
}

func safeTarget(dest, name string) (string, error) {
	name = strings.ReplaceAll(name, "\\", "/")
	if name == "" || strings.HasPrefix(name, "/") || filepath.IsAbs(name) || (len(name) > 1 && name[1] == ':') {
		return "", fmt.Errorf("unsafe path %q in the archive", name)
	}
	clean := filepath.Clean(filepath.FromSlash(name))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe path %q in the archive", name)
	}
	target := filepath.Join(dest, clean)
	rel, err := filepath.Rel(dest, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe path %q in the archive", name)
	}
	return target, nil
}

func write(ctx context.Context, lim *limiter, dest, name string, r io.Reader) (string, error) {
	target, err := safeTarget(dest, name)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return "", err
	}
	defer f.Close()
	buf := make([]byte, 256<<10)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, rerr := r.Read(buf)
		if n > 0 {
			lim.bytes += int64(n)
			if lim.bytes > maxBytes {
				return "", errors.New("the archive expands to more than 200 GB, refusing to continue")
			}
			if _, err := f.Write(buf[:n]); err != nil {
				return "", err
			}
		}
		if rerr == io.EOF {
			return target, nil
		}
		if rerr != nil {
			return "", rerr
		}
	}
}

func Extract(ctx context.Context, archive, dest, password string) ([]string, error) {
	kind, ok := KindOf(archive)
	if !ok {
		return nil, ErrUnsupported
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return nil, err
	}
	lim := &limiter{}
	switch kind {
	case Zip:
		return extractZip(ctx, lim, archive, dest)
	case Tar, TarGz, TarBz:
		return extractTar(ctx, lim, kind, archive, dest)
	case Rar:
		return extractRar(ctx, lim, archive, dest, password)
	default:
		return extractSevenZip(ctx, lim, archive, dest, password)
	}
}

func extractZip(ctx context.Context, lim *limiter, archive, dest string) ([]string, error) {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	var out []string
	for _, f := range z.File {
		if err := lim.file(); err != nil {
			return out, err
		}
		if f.FileInfo().IsDir() {
			if t, err := safeTarget(dest, f.Name); err == nil {
				os.MkdirAll(t, 0o755)
			}
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if f.Flags&0x1 != 0 {
			return out, ErrPassword
		}
		rc, err := f.Open()
		if err != nil {
			return out, err
		}
		p, err := write(ctx, lim, dest, f.Name, rc)
		rc.Close()
		if err != nil {
			return out, err
		}
		out = append(out, p)
	}
	return out, nil
}

func extractTar(ctx context.Context, lim *limiter, kind Kind, archive, dest string) ([]string, error) {
	f, err := os.Open(archive)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r io.Reader = f
	switch kind {
	case TarGz:
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		r = gz
	case TarBz:
		r = bzip2.NewReader(f)
	}
	tr := tar.NewReader(r)
	var out []string
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		if err := lim.file(); err != nil {
			return out, err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if t, err := safeTarget(dest, h.Name); err == nil {
				os.MkdirAll(t, 0o755)
			}
		case tar.TypeReg:
			p, err := write(ctx, lim, dest, h.Name, tr)
			if err != nil {
				return out, err
			}
			out = append(out, p)
		}
	}
}

func extractRar(ctx context.Context, lim *limiter, archive, dest, password string) ([]string, error) {
	var opts []rardecode.Option
	if password != "" {
		opts = append(opts, rardecode.Password(password))
	}
	r, err := rardecode.OpenReader(archive, opts...)
	if err != nil {
		if errors.Is(err, rardecode.ErrArchiveEncrypted) || errors.Is(err, rardecode.ErrBadPassword) {
			return nil, ErrPassword
		}
		return nil, err
	}
	defer r.Close()
	var out []string
	for {
		h, err := r.Next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			if errors.Is(err, rardecode.ErrArchiveEncrypted) || errors.Is(err, rardecode.ErrBadPassword) {
				return out, ErrPassword
			}
			return out, err
		}
		if err := lim.file(); err != nil {
			return out, err
		}
		if h.IsDir {
			if t, err := safeTarget(dest, h.Name); err == nil {
				os.MkdirAll(t, 0o755)
			}
			continue
		}
		p, err := write(ctx, lim, dest, h.Name, r)
		if err != nil {
			if errors.Is(err, rardecode.ErrBadPassword) {
				return out, ErrPassword
			}
			return out, err
		}
		out = append(out, p)
	}
}

func extractSevenZip(ctx context.Context, lim *limiter, archive, dest, password string) ([]string, error) {
	var (
		r   *sevenzip.ReadCloser
		err error
	)
	if password != "" {
		r, err = sevenzip.OpenReaderWithPassword(archive, password)
	} else {
		r, err = sevenzip.OpenReader(archive)
	}
	if err != nil {
		var pw *sevenzip.ReadError
		if errors.As(err, &pw) || strings.Contains(strings.ToLower(err.Error()), "password") {
			return nil, ErrPassword
		}
		return nil, err
	}
	defer r.Close()
	var out []string
	for _, f := range r.File {
		if err := lim.file(); err != nil {
			return out, err
		}
		if f.FileInfo().IsDir() {
			if t, err := safeTarget(dest, f.Name); err == nil {
				os.MkdirAll(t, 0o755)
			}
			continue
		}
		rc, err := f.Open()
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "password") {
				return out, ErrPassword
			}
			return out, err
		}
		p, err := write(ctx, lim, dest, f.Name, rc)
		rc.Close()
		if err != nil {
			var re *sevenzip.ReadError
			if ctx.Err() == nil && (errors.As(err, &re) || strings.Contains(strings.ToLower(err.Error()), "password") || strings.Contains(strings.ToLower(err.Error()), "checksum")) {
				return out, ErrPassword
			}
			return out, err
		}
		out = append(out, p)
	}
	return out, nil
}
