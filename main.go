package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"github.com/creack/pty"
	"github.com/gliderlabs/ssh"
	"github.com/pkg/sftp"
	flag "github.com/spf13/pflag"
)

func setWinsize(f *os.File, w, h int) {
	syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(syscall.TIOCSWINSZ),
		uintptr(unsafe.Pointer(&struct{ h, w, x, y uint16 }{uint16(h), uint16(w), 0, 0})))
}

func main() {
	user := flag.StringP(`user`, `u`, `root`, `ssh user`)
	passwd := flag.StringP(`password`, `p`, `123456`, `ssh password`)
	command := flag.StringP(`command`, `c`, `sh`, `ssh command`)
	flag.Parse()

	// 1. 定义 SFTP 子系统处理器
	sftpHandler := ssh.SubsystemHandler(func(s ssh.Session) {
		debugStream := io.Discard
		serverOptions := []sftp.ServerOption{
			sftp.WithDebug(debugStream),
		}
		server, err := sftp.NewServer(
			s,
			serverOptions...,
		)
		if err != nil {
			log.Printf("sftp server init error: %s\n", err)
			return
		}
		if err := server.Serve(); err == io.EOF {
			server.Close()
			fmt.Println("sftp client exited session.")
		} else if err != nil {
			fmt.Println("sftp server completed with error:", err)
		}
	})

	sshhandler := func(s ssh.Session) {
		cmd := exec.Command(*command)
		ptyReq, winCh, isPty := s.Pty()
		if isPty {
			cmd.Env = append(cmd.Env, fmt.Sprintf("TERM=%s", ptyReq.Term))
			f, err := pty.Start(cmd)
			if err != nil {
				panic(err)
			}
			go func() {
				for win := range winCh {
					setWinsize(f, win.Width, win.Height)
				}
			}()
			go func() {
				io.Copy(f, s) // stdin
			}()
			io.Copy(s, f) // stdout
			cmd.Wait()
		} else {
			io.WriteString(s, "No PTY requested.\n")
			s.Exit(1)
		}
	}

	server := &ssh.Server{
		Handler: sshhandler,
		Addr:    "0.0.0.0:2222",
		// 注册 SFTP 子系统
		SubsystemHandlers: map[string]ssh.SubsystemHandler{
			"sftp": sftpHandler,
		},
		// 密码认证（示例）
		PasswordHandler: func(ctx ssh.Context, password string) bool {
			return ctx.User() == *user && password == *passwd
		},
	}

	log.Println("SSH/SFTP Server running on :2222...")
	log.Fatal(server.ListenAndServe())
}
