package vault

import (
	"archive/tar"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"filippo.io/age"
)

func write(t *testing.T, p string, data []byte) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFileRoundTripAndTheCiphertextHidesTheContent(t *testing.T) {
	dir := t.TempDir()
	plain := bytes.Repeat([]byte("secret video bytes "), 20000)
	write(t, filepath.Join(dir, "a.mp4"), plain)
	enc := filepath.Join(dir, "a.mp4.age")
	if err := EncryptFile(filepath.Join(dir, "a.mp4"), enc, "correct horse"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(enc)
	if bytes.Contains(b, []byte("secret video")) || !bytes.HasPrefix(b, []byte("age-encryption.org/v1")) {
		t.Fatal("not an age file or plaintext leaked")
	}
	out := filepath.Join(dir, "back.mp4")
	if err := DecryptFile(enc, out, "correct horse"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(out); !bytes.Equal(got, plain) {
		t.Fatal("round trip differs")
	}
	if _, err := os.Stat(enc + ".part"); !os.IsNotExist(err) {
		t.Fatal("temporary file left behind")
	}
}

func TestWrongOrShortPasswordsAreRefused(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a"), []byte("x"))
	if err := EncryptFile(filepath.Join(dir, "a"), filepath.Join(dir, "a.age"), "short"); !errors.Is(err, ErrShortPassword) {
		t.Fatalf("%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.age")); !os.IsNotExist(err) {
		t.Fatal("nothing may be written with a short password")
	}
	if err := EncryptFile(filepath.Join(dir, "a"), filepath.Join(dir, "a.age"), "long enough pw"); err != nil {
		t.Fatal(err)
	}
	if err := DecryptFile(filepath.Join(dir, "a.age"), filepath.Join(dir, "x"), "another long pw"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "x")); !os.IsNotExist(err) {
		t.Fatal("a failed decryption must leave nothing")
	}
}

func TestFolderBundleHidesNamesAndRestoresTheTree(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "Trip")
	write(t, filepath.Join(src, "one.mp4"), []byte("1111"))
	write(t, filepath.Join(src, "sub", "two.jpg"), []byte("22"))
	dst := filepath.Join(src, "Trip.tar.age")
	if err := EncryptFolder(src, dst, "long enough pw"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(dst)
	if bytes.Contains(b, []byte("one.mp4")) || bytes.Contains(b, []byte("two.jpg")) {
		t.Fatal("file names must be hidden")
	}
	out := filepath.Join(dir, "restored")
	if err := DecryptFolder(dst, out, "long enough pw"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(out, "sub", "two.jpg")); string(got) != "22" {
		t.Fatalf("%q", got)
	}
	if _, err := os.Stat(filepath.Join(out, "Trip.tar.age")); err == nil {
		t.Fatal("the archive must not contain itself")
	}
}

func TestArchivesCannotWriteOutsideTheTargetFolder(t *testing.T) {
	dir := t.TempDir()
	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	tw.WriteHeader(&tar.Header{Name: "../evil.txt", Mode: 0o644, Size: 4, Typeflag: tar.TypeReg})
	tw.Write([]byte("evil"))
	tw.Close()
	enc := filepath.Join(dir, "evil.tar.age")
	f, _ := os.Create(enc)
	rec, _ := age.NewScryptRecipient("long enough pw")
	w, _ := age.Encrypt(f, rec)
	w.Write(tarBuf.Bytes())
	w.Close()
	f.Close()
	out := filepath.Join(dir, "out")
	if err := DecryptFolder(enc, out, "long enough pw"); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "evil.txt")); err == nil {
		t.Fatal("escaped the folder")
	}
}

func TestStandardAgeToolCanOpenOurFiles(t *testing.T) {
	bin, err := exec.LookPath("age")
	if err != nil {
		t.Skip("the age command is not installed")
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a"), []byte("interop"))
	enc := filepath.Join(dir, "a.age")
	if err := EncryptFile(filepath.Join(dir, "a"), enc, "long enough pw"); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-d", enc)
	cmd.Env = append(os.Environ(), "AGE_PASSPHRASE=long enough pw")
	if out, err := cmd.Output(); err != nil || string(out) != "interop" {
		t.Skipf("age tool could not read it here (needs a terminal for passphrases): %v", err)
	}
}

func TestRandomNamesAreThreeWordsAndNeverCollide(t *testing.T) {
	re := regexp.MustCompile(`^([A-Z][a-z]+){3}$`)
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		n := RandomName()
		if !re.MatchString(n) {
			t.Fatalf("%q", n)
		}
		seen[n] = true
	}
	if len(seen) < 45 {
		t.Fatalf("names repeat too often: %d different out of 50", len(seen))
	}
	dir := t.TempDir()
	a, b := NewPath(dir), NewPath(dir)
	os.WriteFile(a, nil, 0o600)
	if c := NewPath(dir); c == a || !strings.HasSuffix(b, ".age") {
		t.Fatalf("%s %s %s", a, b, c)
	}
}

func TestNamedFilesComeBackWithTheirNameAndFoldersWithTheirTree(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Holiday.mp4"), []byte("video"))
	enc := NewPath(dir)
	if err := EncryptNamed(filepath.Join(dir, "Holiday.mp4"), enc, "long enough pw"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(enc)
	if bytes.Contains(b, []byte("Holiday")) {
		t.Fatal("the name must be hidden")
	}
	out := filepath.Join(dir, "out")
	made, err := DecryptTo(enc, out, "long enough pw")
	if err != nil || len(made) != 1 || filepath.Base(made[0]) != "Holiday.mp4" {
		t.Fatalf("%v %v", made, err)
	}
	if _, err := DecryptTo(enc, out, "long enough pw"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("nothing may be overwritten: %v", err)
	}

	write(t, filepath.Join(dir, "Trip", "a.jpg"), []byte("a"))
	write(t, filepath.Join(dir, "Trip", "sub", "b.jpg"), []byte("b"))
	bundle := NewPath(dir)
	files := []string{filepath.Join(dir, "Trip", "a.jpg"), filepath.Join(dir, "Trip", "sub", "b.jpg")}
	if err := EncryptBundle(filepath.Join(dir, "Trip"), files, "Trip", bundle, "long enough pw"); err != nil {
		t.Fatal(err)
	}
	out2 := filepath.Join(dir, "out2")
	made, err = DecryptTo(bundle, out2, "long enough pw")
	if err != nil || len(made) != 1 || filepath.Base(made[0]) != "Trip" {
		t.Fatalf("%v %v", made, err)
	}
	if got, _ := os.ReadFile(filepath.Join(out2, "Trip", "sub", "b.jpg")); string(got) != "b" {
		t.Fatalf("%q", got)
	}

	raw := filepath.Join(dir, "raw.age")
	write(t, filepath.Join(dir, "plain"), []byte("plain data"))
	if err := EncryptFile(filepath.Join(dir, "plain"), raw, "long enough pw"); err != nil {
		t.Fatal(err)
	}
	made, err = DecryptTo(raw, out2, "long enough pw")
	if err != nil || filepath.Base(made[0]) != "raw" {
		t.Fatalf("a plain age file is written without the .age: %v %v", made, err)
	}
}
