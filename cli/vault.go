package cli

import (
	"bufio"
	"flag"
	"fmt"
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
	fs := flag.NewFlagSet("encrypt", flag.ExitOnError)
	out := fs.String("o", "", "output file (default: the input name plus .age, or .tar.age for a folder)")
	pwFile := fs.String("password-file", "", "read the password from this file instead of asking")
	fs.Parse(args)
	if fs.NArg() != 1 {
		usage()
		return 2
	}
	src := filepath.Clean(fs.Arg(0))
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
	if info.IsDir() {
		dst := *out
		if dst == "" {
			dst = src + vault.ArchiveSuffix
		}
		err = vault.EncryptFolder(src, dst, pw)
		if err == nil {
			fmt.Fprintln(os.Stderr, "wrote", dst)
		}
	} else {
		dst := *out
		if dst == "" {
			dst = src + vault.Extension
		}
		err = vault.EncryptFile(src, dst, pw)
		if err == nil {
			fmt.Fprintln(os.Stderr, "wrote", dst)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
}

func decryptCmd(args []string) int {
	fs := flag.NewFlagSet("decrypt", flag.ExitOnError)
	out := fs.String("o", "", "output file or folder (default: the input name without .age)")
	pwFile := fs.String("password-file", "", "read the password from this file instead of asking")
	fs.Parse(args)
	if fs.NArg() != 1 {
		usage()
		return 2
	}
	src := fs.Arg(0)
	pw, err := readPassword(*pwFile, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	dst := *out
	if vault.IsArchive(src) {
		if dst == "" {
			dst = strings.TrimSuffix(src, vault.ArchiveSuffix)
		}
		err = vault.DecryptFolder(src, dst, pw)
	} else {
		if dst == "" {
			dst = strings.TrimSuffix(src, vault.Extension)
			if dst == src {
				dst = src + ".decrypted"
			}
		}
		if _, serr := os.Stat(dst); serr == nil {
			fmt.Fprintln(os.Stderr, "error:", dst, "already exists")
			return 1
		}
		err = vault.DecryptFile(src, dst, pw)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	fmt.Fprintln(os.Stderr, "wrote", dst)
	return 0
}
