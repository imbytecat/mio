package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"golang.org/x/term"

	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/store"
)

// The new password never appears in process arguments or shell history.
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
	password, err := prompt("新的管理员密码（至少 8 个字符）：")
	if err != nil {
		return "", err
	}
	again, err := prompt("再次输入：")
	if err != nil {
		return "", err
	}
	if password != again {
		return "", errors.New("两次输入的密码不一致，未修改")
	}
	return password, nil
}

func resetPassword(args []string) error {
	flags := flag.NewFlagSet("mio reset-password", flag.ExitOnError)
	dir := dataOption(flags)
	flags.Usage = func() {
		fmt.Fprintln(os.Stderr, "用法：mio reset-password [-data 数据目录]\n重置管理员密码。所有浏览器会退出登录，Agent 需要重新添加。\n密码从终端或标准输入读取。")
		flags.PrintDefaults()
	}
	flags.Parse(args)
	if flags.NArg() != 0 {
		return errors.New("请勿把密码写在命令行参数里，按提示输入即可")
	}
	if err := stepDown(*dir); err != nil {
		return err
	}
	st, err := store.Open(*dir, false)
	if err != nil {
		return err
	}
	defer st.Close()
	password, err := readPassword(os.Stdin)
	if err != nil {
		return err
	}
	if err := auth.ResetPassword(st.DB(), password); err != nil {
		return err
	}
	fmt.Println("管理员密码已重置。所有浏览器已退出登录，Agent 需要重新添加。")
	return nil
}
