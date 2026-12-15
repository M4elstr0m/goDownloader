package cli

import (
	"bufio"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"

	"godownloader/vault"
)

func readPassword(file string, confirm bool) (string, error) {
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		return strings.TrimRight(string(b), "\r\n"), nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", fmt.Errorf("no password on standard input")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	fmt.Fprint(os.Stderr, "Password: ")
	first, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	if confirm {
		fmt.Fprint(os.Stderr, "Again: ")
		again, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		if string(again) != string(first) {
			return "", fmt.Errorf("the two passwords are different")
		}
	}
	return string(first), nil
}

func encryptCmd(args []string) int {
	fl := flag.NewFlagSet("encrypt", flag.ExitOnError)
	out := fl.String("o", "", "output file (default: a random three word name ending in .age, next to the input)")
	pwFile := fl.String("password-file", "", "read the password from this file instead of asking")
	fl.Parse(args)
	if fl.NArg() != 1 {
		usage()
		return 2
	}
	src := filepath.Clean(fl.Arg(0))
	info, err := os.Stat(src)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	pw, err := readPassword(*pwFile, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	parent := filepath.Dir(src)
	dst := *out
	if dst == "" {
		dst = vault.NewPath(parent)
	}
	if info.IsDir() {
		var files []string
		err = filepath.WalkDir(src, func(p string, d fs.DirEntry, werr error) error {
			if werr == nil && d.Type().IsRegular() {
				files = append(files, p)
			}
			return werr
		})
		if err == nil {
			err = vault.EncryptBundle(src, files, filepath.Base(src), dst, pw)
		}
	} else {
		err = vault.EncryptNamed(src, dst, pw)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	fmt.Fprintln(os.Stderr, "wrote", dst)
	return 0
}

func decryptCmd(args []string) int {
	fl := flag.NewFlagSet("decrypt", flag.ExitOnError)
	out := fl.String("o", "", "output folder (default: next to the encrypted file)")
	pwFile := fl.String("password-file", "", "read the password from this file instead of asking")
	fl.Parse(args)
	if fl.NArg() != 1 {
		usage()
		return 2
	}
	src := fl.Arg(0)
	pw, err := readPassword(*pwFile, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	dir := *out
	if dir == "" {
		dir = filepath.Dir(src)
	}
	made, err := vault.DecryptTo(src, dir, pw)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	for _, m := range made {
		fmt.Fprintln(os.Stderr, "wrote", m)
	}
	return 0
}
