package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"golang.org/x/term"

	"github.com/imbytecat/mio/internal/service"
)

// A password never appears in process arguments or the shell's command history.
func readPassword(input *os.File) (string, error) {
	fd := int(input.Fd())
	if !term.IsTerminal(fd) {
		scanner := bufio.NewScanner(io.LimitReader(input, 1024))
		if !scanner.Scan() {
			return "", errors.New("请从标准输入提供一行新密码")
		}
		return scanner.Text(), nil
	}
	prompt := func(label string) (string, error) {
		fmt.Fprint(os.Stderr, label)
		password, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		return string(password), err
	}
	password, err := prompt("新的管理员密码（12 到 128 个字符）：")
	if err != nil {
		return "", err
	}
	again, err := prompt("再次输入新密码：")
	if err != nil {
		return "", err
	}
	if password != again {
		return "", errors.New("两次输入的密码不一致，未修改密码")
	}
	return password, nil
}

func resetPassword(args []string) error {
	flags := flag.NewFlagSet("mio reset-password", flag.ExitOnError)
	dir := flags.String("data", defaultDataDir, "Mio 数据目录")
	flags.Usage = func() {
		fmt.Fprintln(os.Stderr, "用法：mio reset-password [-data 数据目录]\n重置管理员密码并退出所有面板会话。密码由终端或标准输入读取。")
		flags.PrintDefaults()
	}
	flags.Parse(args)
	if flags.NArg() != 0 {
		return errors.New("请勿将密码作为命令行参数，请在终端按提示输入")
	}
	password, err := readPassword(os.Stdin)
	if err != nil {
		return err
	}
	if err := service.ResetPassword(*dir, password); err != nil {
		return err
	}
	fmt.Println("管理员密码已重置，所有面板会话已退出。")
	return nil
}
