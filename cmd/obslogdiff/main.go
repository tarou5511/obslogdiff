// Command obslogdiff は、OBSの調子の良い日と悪い日のログを比べる。
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/tarou5511/obslogdiff/internal/diagnose"
	"github.com/tarou5511/obslogdiff/internal/obslog"
	"github.com/tarou5511/obslogdiff/internal/report"
	"github.com/tarou5511/obslogdiff/internal/sample"
	"github.com/tarou5511/obslogdiff/internal/web"
)

const usage = `使い方:
  obslogdiff                           ブラウザで画面を開く
  obslogdiff 良いログ.txt 悪いログ.txt   結果を文字で表示する
  obslogdiff -sample                   見本の結果を表示する

指定:
  -json        結果をJSONで出力する
  -logs DIR    OBSのログの保存先を指定する(画面で使う)
  -no-browser  ブラウザを開かず、アドレスだけを表示する
  -version     版を表示する

終了コード: 0 比べられた / 1 ログを読めなかった / 2 使い方の誤り
`

const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, openBrowser)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, open func(string) error) int {
	flags := flag.NewFlagSet("obslogdiff", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	asJSON := flags.Bool("json", false, "")
	useSample := flags.Bool("sample", false, "")
	logs := flags.String("logs", defaultLogDir(), "")
	noBrowser := flags.Bool("no-browser", false, "")
	version := flags.Bool("version", false, "")

	fail := func(code int, message string) int {
		fmt.Fprintln(stderr, message)
		if code == exitUsage {
			fmt.Fprint(stderr, "\n", usage)
		}
		return code
	}
	// flagは最初のファイル名で読むのをやめるので、ファイル名の後ろの指定も読めるように繰り返す。
	var paths []string
	for rest := args; ; {
		if err := flags.Parse(rest); errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usage)
			return exitOK
		} else if err != nil {
			return fail(exitUsage, "知らない指定か、値の足りない指定があります。")
		}
		if flags.NArg() == 0 {
			break
		}
		paths, rest = append(paths, flags.Arg(0)), flags.Args()[1:]
	}

	var result *diagnose.Report
	var err error
	switch {
	case *version:
		fmt.Fprintln(stdout, "obslogdiff", buildVersion())
		return exitOK
	case *useSample && len(paths) > 0:
		return fail(exitUsage, "-sample とファイルは同時に指定できません。")
	case *useSample:
		result, err = sample.Report()
	case len(paths) == 2:
		result, err = compareFiles(paths[0], paths[1])
	case len(paths) == 0 && *asJSON:
		return fail(exitUsage, "-json を使うときは、ログを2つ指定してください。")
	case len(paths) == 0:
		if *noBrowser {
			open = nil
		}
		if err := serve(ctx, *logs, stdout, open); err != nil {
			return fail(exitError, "画面を開始できませんでした。")
		}
		return exitOK
	default:
		return fail(exitUsage, "ログは2つ指定してください(良いログ、悪いログの順)。")
	}
	if err != nil {
		for _, m := range diagnose.Messages(err) {
			fmt.Fprintln(stderr, m)
		}
		return exitError
	}
	write := report.Text
	if *asJSON {
		write = report.JSON
	}
	if err := write(stdout, result); err != nil {
		return fail(exitError, "結果を出力できませんでした。")
	}
	return exitOK
}

func compareFiles(good, bad string) (*diagnose.Report, error) {
	var in [2]diagnose.Input
	var errs [2]error
	for i, path := range []string{good, bad} {
		data, err := readFile(path)
		if err != nil {
			errs[i] = &diagnose.InputError{Side: []diagnose.Side{diagnose.Good, diagnose.Bad}[i], Err: err}
		}
		in[i] = diagnose.Input{Name: path, Data: data}
	}
	if err := errors.Join(errs[:]...); err != nil {
		return nil, err
	}
	return diagnose.Run(in[0], in[1])
}

func readFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return obslog.Read(f)
}

// serve は、同じPCだけから使える画面を出し、ctx が終わるまで待つ(R7.4、R8.1)。
func serve(ctx context.Context, logDir string, stdout io.Writer, open func(string) error) error {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	host, token := l.Addr().String(), rand.Text()
	srv := &http.Server{
		Handler:           web.New(web.Options{Host: host, Token: token, LogDir: logDir}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       time.Minute,
		WriteTimeout:      time.Minute,
		IdleTimeout:       2 * time.Minute,
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()

	url := "http://" + host + "/?t=" + token
	fmt.Fprintf(stdout, "画面のアドレス: %s\n終わるときは、この画面を閉じるか Ctrl+C を押してください。\n", url)
	if open != nil {
		if err := open(url); err != nil {
			fmt.Fprintln(stdout, "ブラウザを開けませんでした。上のアドレスをブラウザに貼り付けてください。")
		}
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	wait, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := srv.Shutdown(wait); err != nil {
		return srv.Close()
	}
	return nil
}

func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// defaultLogDir は、OBSの標準のログの保存先を返す。
func defaultLogDir() string {
	base, err := os.UserConfigDir() // Windowsは%APPDATA%、Macは~/Library/Application Support、Linuxは~/.config
	if err != nil {
		return ""
	}
	return filepath.Join(base, "obs-studio", "logs")
}

func buildVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}
