package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"

	"github.com/claude-20max-auto/claude-sepa/internal/webui"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8787", "监听地址")
	dataDir := flag.String("data", "data", "数据目录（代理池/任务/导出）")
	open := flag.Bool("open", true, "启动后打开浏览器")
	flag.Parse()

	srv, err := webui.New(*addr, *dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化失败: %v\n", err)
		os.Exit(1)
	}

	url := "http://" + *addr + "/"
	if *open {
		go func() {
			_ = openBrowser(url)
		}()
	}

	fmt.Printf("数据目录: %s\n", *dataDir)
	if err := srv.ListenAndServe(); err != nil {
		fmt.Fprintf(os.Stderr, "服务退出: %v\n", err)
		os.Exit(1)
	}
}

func openBrowser(url string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}
