package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"golang.org/x/term"

	"github.com/imbytecat/mio/internal/store"
)

// backup writes the file the panel offers as a backup, whether or not Mio is
// running.
func backup(args []string) error {
	flags := flag.NewFlagSet("mio backup", flag.ExitOnError)
	dir := dataOption(flags)
	flags.Usage = func() {
		fmt.Fprintln(os.Stderr, "用法：mio backup [-data 数据目录] 文件\n备份到文件，“-”表示标准输出。可在 Mio 运行时使用，恢复请前往“设置 → 常规”。")
		flags.PrintDefaults()
	}
	flags.Parse(args)
	if flags.NArg() != 1 {
		flags.Usage()
		os.Exit(2)
	}
	if flags.Arg(0) == "-" && term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("备份内容无法输出到终端，请使用 > 写入文件")
	}
	if err := stepDown(*dir); err != nil {
		return err
	}
	st, err := store.OpenShared(*dir)
	if err != nil {
		return err
	}
	defer st.Close()
	if name := flags.Arg(0); name != "-" {
		if err := st.ExportTo(name); err != nil {
			return err
		}
		fmt.Println("已备份到", name)
		return nil
	}
	path, err := st.Export()
	if err != nil {
		return err
	}
	defer os.Remove(path)
	from, err := os.Open(path)
	if err != nil {
		return err
	}
	defer from.Close()
	_, err = io.Copy(os.Stdout, from)
	return err
}
