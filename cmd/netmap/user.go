package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"

	"golang.org/x/term"

	"github.com/praetorianer777/netmap/internal/auth"
)

const userUsage = "usage: netmap user add [--data-dir DIR] <name>"

// runUser adds a user to the data folder. The password comes from in:
// asked twice without echo when in is a terminal, else its first line,
// so that it never shows up in the process list or the shell history.
func runUser(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || args[0] != "add" {
		return errors.New(userUsage)
	}
	fs := flag.NewFlagSet("netmap user add", flag.ContinueOnError)
	fs.SetOutput(out)
	dataDir := fs.String("data-dir", "", "folder the users are kept in (default $"+dataDirEnv+", else "+defaultDataDir+")")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	name := fs.Arg(0)
	if fs.NArg() > 0 {
		if err := fs.Parse(fs.Args()[1:]); err != nil {
			return err
		}
	}
	if name == "" || fs.NArg() > 0 {
		return errors.New(userUsage)
	}
	if *dataDir == "" {
		*dataDir = os.Getenv(dataDirEnv)
	}
	if *dataDir == "" {
		*dataDir = defaultDataDir
	}
	password, err := readPassword(name, in, out)
	if err != nil {
		return err
	}
	if err := auth.AddUser(*dataDir, name, password); err != nil {
		return err
	}
	fmt.Fprintf(out, "netmap: added user %s to %s\n", name, *dataDir)
	return nil
}

func readPassword(name string, in io.Reader, out io.Writer) ([]byte, error) {
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprintf(out, "Password for %s: ", name)
		p, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(out)
		if err != nil {
			return nil, err
		}
		fmt.Fprint(out, "Again: ")
		again, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(out)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(p, again) {
			return nil, errors.New("the passwords differ")
		}
		return p, nil
	}
	line, err := bufio.NewReader(io.LimitReader(in, auth.MaxPasswordLen+2)).ReadBytes('\n')
	if err != nil && err != io.EOF {
		return nil, err
	}
	return bytes.TrimRight(line, "\r\n"), nil
}

// isLoopback reports whether addr can be reached from the local machine
// only. An unspecified address such as 0.0.0.0 or :: listens on every
// interface and is not loopback.
func isLoopback(addr net.Addr) bool {
	tcp, ok := addr.(*net.TCPAddr)
	return ok && tcp.IP.IsLoopback()
}
