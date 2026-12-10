package fleet

import (
	"archive/zip"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/safego"
)

// 一键安装：npm 包装到 <CLI 根>\npm，下载器装到 <CLI 根>\<id>。后台执行，同一工具同时只装一个。
// 不改系统 / 用户 PATH：查找命令和终端 PATH 由 cliDirs 补上。

const (
	InstallRunning = "running"
	InstallOK      = "ok"
	InstallFailed  = "failed"
)

type installJob struct {
	mu    sync.Mutex
	state string
	log   []byte
}

func (j *installJob) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.log = append(j.log, p...)
	if n := len(j.log); n > 16<<10 { // 只留最近 16KB
		j.log = j.log[n-16<<10:]
	}
	return len(p), nil
}

func (j *installJob) logf(format string, a ...any) { _, _ = fmt.Fprintf(j, format+"\n", a...) }

var (
	installMu   sync.Mutex
	installJobs = map[string]*installJob{}
)

// InstallStatus 返回某工具最近一次安装的状态与日志尾部；没装过返回空串。
func InstallStatus(id string) (state, log string) {
	installMu.Lock()
	j := installJobs[id]
	installMu.Unlock()
	if j == nil {
		return "", ""
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.state, string(j.log)
}

// InstallAgent 在后台安装一个工具，立即返回；进度看 InstallStatus。
func (u *Usecase) InstallAgent(id string) error {
	p, ok := findPreset(id)
	if !ok || p.ID == "shell" {
		return apierror.BadRequest(domain, "unknown agent: "+id)
	}
	if p.Install == "" {
		return apierror.FailedPrecondition(domain, p.Label+" 没有登记安装方式，请按官方文档手动安装")
	}
	root := CLIRoot()
	if root == "" {
		return apierror.FailedPrecondition(domain, "未配置 ARANEA_FLEET_CLI_ROOT")
	}
	if err := preflightInstall(p, root); err != nil {
		return apierror.FailedPrecondition(domain, err.Error())
	}
	installMu.Lock()
	if j := installJobs[id]; j != nil && j.state == InstallRunning {
		installMu.Unlock()
		return apierror.FailedPrecondition(domain, p.Label+" 正在安装")
	}
	j := &installJob{state: InstallRunning}
	installJobs[id] = j
	installMu.Unlock()

	safego.Go(u.ctx, "fleet-install-"+id, func() {
		// 总时长放宽（TRAE 2.0 有 170 MB，慢网要很久）；真卡住由下载的「3 分钟没进展」判定
		ctx, cancel := context.WithTimeout(u.ctx, 90*time.Minute)
		defer cancel()
		j.logf("安装 %s（%s）到 %s", p.Label, p.Install, root)
		err := runInstall(ctx, p, root, j)
		state := InstallOK
		if err == nil {
			if path, lerr := lookCommand(p.Command); lerr != nil {
				err = fmt.Errorf("安装完成但找不到命令 %s", p.Command)
			} else {
				j.logf("完成：%s", path)
			}
		}
		if err != nil {
			state = InstallFailed
			j.logf("失败：%v", err)
		}
		if state == InstallOK {
			u.recordInstalled(p.ID) // 先记版本再报完成，页面拿到「已装」时版本已经在
		}
		j.mu.Lock()
		j.state = state
		j.mu.Unlock()
	})
	return nil
}

func isDockerContainer() bool {
	return runtime.GOOS == "linux" && fileExists("/.dockerenv")
}

// preflightInstall 在启动后台安装协程前同步检查运行环境（Node/npm、平台下载器、目录可写），
// 避免精简容器或缺少 Node 时先弹「开始更新」再后台秒败。
func preflightInstall(p AgentPreset, root string) error {
	if _, ok := strings.CutPrefix(p.Install, "npm:"); ok {
		if _, _, err := resolveNpmRunner(); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(root, "npm"), 0o755); err != nil {
			return fmt.Errorf("无法创建 CLI 安装目录 %s：%w", filepath.Join(root, "npm"), err)
		}
		return nil
	}
	if rawCmd, ok := strings.CutPrefix(p.Install, "cmd:"); ok {
		fields := strings.Fields(rawCmd)
		if len(fields) == 0 || unsafeCmdMetaRe.MatchString(rawCmd) {
			return fmt.Errorf("%s 的自定义安装/更新命令格式无效", p.Label)
		}
		if isDockerContainer() {
			return fmt.Errorf("当前后端运行在精简容器内，无法执行宿主机命令（%s），请切换到宿主机模式（docker/host.ps1 -Action up）", fields[0])
		}
		if _, err := lookCommand(fields[0]); err != nil {
			return fmt.Errorf("本机未找到命令 %s（请先按官方说明完成首次安装并加入 PATH，之后即可在此一键更新）", fields[0])
		}
		if err := os.MkdirAll(root, 0o755); err != nil {
			return fmt.Errorf("无法创建 CLI 安装目录 %s：%w", root, err)
		}
		return nil
	}
	fn := archiveInstallers[p.Install]
	if fn == nil {
		return fmt.Errorf("未知安装方式 %q", p.Install)
	}
	if isDockerContainer() {
		return fmt.Errorf("当前后端运行在精简容器内，无法管理宿主机编码工具（%s），请切换到宿主机模式（docker/host.ps1 -Action up）", p.Label)
	}
	if runtime.GOOS != "windows" && !crossPlatformInstallers[p.Install] {
		return fmt.Errorf("%s 的下载器只支持 Windows，其他系统请用官方安装脚本", p.Label)
	}
	if p.Install == "antigravity" {
		if _, err := antigravityPlatform(); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("无法创建 CLI 安装目录 %s：%w", root, err)
	}
	return nil
}

// resolveNpmRunner 兼容 Windows（<nodeDir>\node_modules\npm\bin\npm-cli.js）与
// Linux/macOS（../lib/node_modules/npm/bin/npm-cli.js 或 PATH 上的 npm）。
// Windows 上优先直接用 node 跑 npm-cli.js，规避 cmd.exe 剥掉带空格路径（Program Files）引号的问题。
func resolveNpmRunner() (exe string, baseArgs []string, err error) {
	node, lerr := exec.LookPath("node")
	if lerr != nil {
		if isDockerContainer() {
			return "", nil, fmt.Errorf("当前后端运行在精简容器内（未安装 Node.js 且无宿主机 CLI 目录），请切换到宿主机模式（docker/host.ps1 -Action up）后再更新编码工具")
		}
		return "", nil, fmt.Errorf("找不到 node（npm 包需要安装 Node.js 18+）")
	}
	nodeDir := filepath.Dir(node)
	candidates := []string{
		filepath.Join(nodeDir, "node_modules", "npm", "bin", "npm-cli.js"),
		filepath.Join(nodeDir, "..", "lib", "node_modules", "npm", "bin", "npm-cli.js"),
		filepath.Join(nodeDir, "..", "lib", "node", "node_modules", "npm", "bin", "npm-cli.js"),
	}
	for _, cli := range candidates {
		if fileExists(cli) {
			return node, []string{cli}, nil
		}
	}
	if runtime.GOOS != "windows" {
		if npmBin, nerr := exec.LookPath("npm"); nerr == nil {
			return npmBin, nil, nil
		}
	}
	return "", nil, fmt.Errorf("找不到 npm（已检查 %s）", candidates[0])
}

func runInstall(ctx context.Context, p AgentPreset, root string, out io.Writer) error {
	if pkgs, ok := strings.CutPrefix(p.Install, "npm:"); ok { // 可写多个包，空格分隔
		return npmInstall(ctx, strings.Fields(pkgs), filepath.Join(root, "npm"), out)
	}
	if rawCmd, ok := strings.CutPrefix(p.Install, "cmd:"); ok {
		return runCustomInstallCmd(ctx, strings.Fields(rawCmd), root, out)
	}
	fn := archiveInstallers[p.Install]
	if fn == nil {
		return fmt.Errorf("未知安装方式 %q", p.Install)
	}
	if runtime.GOOS != "windows" && !crossPlatformInstallers[p.Install] {
		return fmt.Errorf("%s 的下载器只支持 Windows，其他系统请用官方安装脚本", p.Label)
	}
	return fn(ctx, filepath.Join(root, p.ID), out)
}

func runCustomInstallCmd(ctx context.Context, argv []string, root string, out io.Writer) error {
	if len(argv) == 0 {
		return fmt.Errorf("empty custom install command")
	}
	exe, err := lookCommand(argv[0])
	if err != nil {
		return fmt.Errorf("找不到命令 %s：%w", argv[0], err)
	}
	var cmd *exec.Cmd
	lower := strings.ToLower(exe)
	if runtime.GOOS == "windows" && (strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat")) {
		cmd = exec.CommandContext(ctx, comspec(), append([]string{"/d", "/c", exe}, argv[1:]...)...)
	} else {
		cmd = exec.CommandContext(ctx, exe, argv[1:]...)
	}
	cmd.Dir = root
	pathParts := append(cliDirs(), os.Getenv("PATH"))
	cmd.Env = append(os.Environ(), "PATH="+strings.Join(pathParts, string(os.PathListSeparator)), "CI=1")
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run()
}

// cleanStaleNpmTempDirs 清理 Windows 上中断升级遗留的 node_modules/.pkg-xxxx 临时目录，避免下次更新触发 ENOTEMPTY。
func cleanStaleNpmTempDirs(prefix string, pkgs []string) {
	nm := filepath.Join(prefix, "node_modules")
	targets := map[string]string{} // dir -> dotPrefix
	for _, spec := range pkgs {
		name := spec
		if at := strings.LastIndex(name, "@"); at > 0 {
			name = name[:at]
		}
		if strings.HasPrefix(name, "@") {
			if slash := strings.IndexByte(name, '/'); slash > 1 {
				scope, sub := name[:slash], name[slash+1:]
				targets[filepath.Join(nm, scope)] = "." + sub + "-"
				continue
			}
		}
		targets[nm] = "." + name + "-"
	}
	for dir, dotPrefix := range targets {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() && strings.HasPrefix(e.Name(), dotPrefix) {
				_ = os.RemoveAll(filepath.Join(dir, e.Name()))
			}
		}
	}
}

func summarizeNpmInstallErr(runErr error, output string) error {
	low := strings.ToLower(output)
	switch {
	case strings.Contains(low, "ebusy") || strings.Contains(low, "eperm") || strings.Contains(low, "access is denied"):
		return fmt.Errorf("目标工具正在运行或文件被占用，请先关闭正在使用它的终端/任务后再更新（%v）", runErr)
	case strings.Contains(low, "eacces"):
		return fmt.Errorf("安装目录没有写入权限（EACCES）：%v", runErr)
	case containsAny(low, "etimedout", "econnreset", "enotfound", "eai_again", "network request", "fetch failed"):
		return fmt.Errorf("连接 npm 仓库超时或网络中断，请检查网络/代理后重试（%v）", runErr)
	}
	for _, line := range slicesReverse(nonEmptyLines(output)) {
		trimmed := strings.TrimSpace(line)
		l := strings.ToLower(trimmed)
		if strings.HasPrefix(l, "npm error ") || strings.HasPrefix(l, "npm err! ") {
			msg := strings.TrimSpace(trimmed[strings.IndexByte(trimmed, ' ')+1:])
			msg = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(msg, "error"), "ERR!"))
			if msg != "" && !strings.HasPrefix(strings.ToLower(msg), "a complete log of this run") {
				return fmt.Errorf("%s", msg)
			}
		}
	}
	return runErr
}

func slicesReverse(in []string) []string {
	out := make([]string, len(in))
	for i := range in {
		out[len(in)-1-i] = in[i]
	}
	return out
}

// npmInstall 直接用 resolveNpmRunner 跑 npm：Windows 上用 node 调 npm-cli.js 规避带空格路径引号问题，
// 自动清理残留 .pkg-* 临时目录并在命中 ENOTEMPTY 时自动重试一次。
func npmInstall(ctx context.Context, pkgs []string, prefix string, out io.Writer) error {
	exe, baseArgs, err := resolveNpmRunner()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(prefix, 0o755); err != nil {
		return err
	}
	cleanStaleNpmTempDirs(prefix, pkgs)
	// 下载缓存也放进 CLI 根目录，不占 C 盘；http 级日志当进度看
	cache := filepath.Join(filepath.Dir(prefix), ".npm-cache")
	runOnce := func() (string, error) {
		args := append([]string(nil), baseArgs...)
		args = append(args, "install", "-g", "--prefix", prefix, "--cache", cache, "--no-fund", "--no-audit", "--loglevel=http")
		for _, p := range pkgs {
			args = append(args, p+"@latest")
		}
		var buf strings.Builder
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Env = append(os.Environ(),
			"NPM_CONFIG_UPDATE_NOTIFIER=false",
			"NPM_CONFIG_FUND=false",
			"NPM_CONFIG_AUDIT=false",
			"CI=1",
		)
		w := io.MultiWriter(out, &buf)
		cmd.Stdout, cmd.Stderr = w, w
		err := cmd.Run()
		return buf.String(), err
	}
	rawOut, runErr := runOnce()
	if runErr != nil && strings.Contains(strings.ToLower(rawOut), "enotempty") {
		_, _ = fmt.Fprintln(out, "检测到残留临时目录（ENOTEMPTY），自动清理并重试…")
		cleanStaleNpmTempDirs(prefix, pkgs)
		rawOut, runErr = runOnce()
	}
	if runErr != nil {
		return summarizeNpmInstallErr(runErr, rawOut)
	}
	return nil
}

// archiveInstallers 是不走 npm 的官方安装来源。官方脚本多写死装到 %LOCALAPPDATA% 并改用户 PATH，
// 所以照搬官方发布清单与校验逻辑，统一落盘到 <CLI 根>\<id>。
var archiveInstallers = map[string]func(ctx context.Context, dir string, out io.Writer) error{
	"trae":        installTrae,
	"cursor":      installCursor,
	"antigravity": installAntigravity,
}

// crossPlatformInstallers 标记同时支持 Windows / Linux / macOS 的内置官方下载器。
var crossPlatformInstallers = map[string]bool{
	"antigravity": true,
}

// 来源：https://antigravity.google/cli/install.ps1（官方自动更新清单服务，按 <os>_<arch>.json 下发版本、签名下载地址与 SHA-512）
var antigravityManifestBaseURL = "https://antigravity-cli-auto-updater-974169037036.us-central1.run.app/manifests"

type antigravityManifest struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	SHA512  string `json:"sha512"`
}

func antigravityPlatform() (string, error) {
	switch runtime.GOOS {
	case "windows", "linux", "darwin":
	default:
		return "", fmt.Errorf("Antigravity CLI 暂不支持当前操作系统 %s", runtime.GOOS)
	}
	switch runtime.GOARCH {
	case "amd64", "arm64":
	default:
		return "", fmt.Errorf("Antigravity CLI 暂不支持当前架构 %s", runtime.GOARCH)
	}
	return runtime.GOOS + "_" + runtime.GOARCH, nil
}

func antigravityManifestURL() (string, error) {
	plat, err := antigravityPlatform()
	if err != nil {
		return "", err
	}
	return strings.TrimRight(antigravityManifestBaseURL, "/") + "/" + plat + ".json", nil
}

func installAntigravity(ctx context.Context, dir string, out io.Writer) error {
	manURL, err := antigravityManifestURL()
	if err != nil {
		return err
	}
	var man antigravityManifest
	if err := fetchJSON(ctx, manURL, &man); err != nil {
		return fmt.Errorf("获取 Antigravity 发布清单失败：%w", err)
	}
	if strings.TrimSpace(man.URL) == "" || strings.TrimSpace(man.Version) == "" {
		return fmt.Errorf("Antigravity 发布清单缺少下载地址或版本号")
	}
	fmt.Fprintf(out, "下载 Antigravity CLI %s（%s）\n", man.Version, man.URL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, man.URL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载失败：HTTP %d", resp.StatusCode)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	binName := "agy"
	if runtime.GOOS == "windows" {
		binName = "agy.exe"
	}
	stagePath := filepath.Join(dir, binName+".download")
	_ = os.Remove(stagePath)
	f, err := os.OpenFile(stagePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	defer os.Remove(stagePath)
	hasher := sha512.New()
	n, copyErr := io.Copy(io.MultiWriter(f, hasher), io.TeeReader(resp.Body, &progress{out: out, total: resp.ContentLength}))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if want := strings.ToLower(strings.TrimSpace(man.SHA512)); want != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if got != want {
			return fmt.Errorf("SHA-512 校验失败（期望 %s，实际 %s）", want[:min(16, len(want))], got[:min(16, len(got))])
		}
	}
	dstPath := filepath.Join(dir, binName)
	oldPath := dstPath + ".old"
	_ = os.Remove(oldPath)
	if fileExists(dstPath) {
		if err := os.Rename(dstPath, oldPath); err != nil {
			return fmt.Errorf("旧版 agy 正在运行，请先关闭使用它的任务或终端后再更新：%w", err)
		}
	}
	if err := os.Rename(stagePath, dstPath); err != nil {
		_ = os.Rename(oldPath, dstPath)
		return err
	}
	_ = os.Remove(oldPath)
	fmt.Fprintf(out, "已安装 Antigravity CLI %s（%.1f MB）\n", man.Version, float64(n)/(1<<20))
	return nil
}

// moveAsideTraeV1 在 dir 是 1.0（有 trae-cli.exe，此外只有它的两个别名和早先装 2.0 失败留下的 state 目录）时
// 把它挪到 dir.v1-<时间>；别的情况（已是 2.0、空目录）不动。
func moveAsideTraeV1(dir string) (bak string, moved bool, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil || !fileExists(filepath.Join(dir, "trae-cli.exe")) {
		return "", false, nil
	}
	for _, e := range entries {
		n := strings.ToLower(e.Name())
		if e.IsDir() && n == "state" {
			continue
		}
		if e.IsDir() || (n != "trae-cli.exe" && n != "traecli.exe" && n != "trae-agent.exe") {
			return "", false, nil
		}
	}
	bak = dir + ".v1-" + time.Now().Format("20060102-150405")
	if err := os.Rename(dir, bak); err != nil {
		return "", false, fmt.Errorf("挪开 TRAE 1.0 目录失败（可能还有 TRAE 在运行，先关掉再试）：%w", err)
	}
	return bak, true, nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// 来源：https://cursor.com/install?win32=true（脚本首行给出版本包前缀）
var cursorScriptURL = "https://cursor.com/install?win32=true"

var (
	cursorURLRe = regexp.MustCompile(`\$downloadUrl\s*=\s*'([^']+)'`)
	cursorVerRe = regexp.MustCompile(`\$version\s*=\s*'([0-9A-Za-z][0-9A-Za-z._-]*)'`)
)

func installCursor(ctx context.Context, dir string, out io.Writer) error {
	script, err := httpText(ctx, cursorScriptURL)
	if err != nil {
		return err
	}
	um, vm := cursorURLRe.FindStringSubmatch(script), cursorVerRe.FindStringSubmatch(script)
	if um == nil || vm == nil || !strings.HasPrefix(um[1], "https://downloads.cursor.com/") {
		return fmt.Errorf("Cursor 安装脚本格式变了，找不到版本包地址")
	}
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	tmp := dir + ".download"
	if err := downloadUnzip(ctx, um[1]+"windows/"+arch+"/agent-cli-package.zip", tmp, out); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	// 官方布局：<根>\versions\<版本>\ 放包内容，<根>\cursor-agent.* 是从版本目录复制出来的启动器。
	verDir := filepath.Join(dir, "versions", vm[1])
	if err := os.MkdirAll(filepath.Dir(verDir), 0o755); err != nil {
		return err
	}
	if err := swapDir(filepath.Join(tmp, "dist-package"), verDir); err != nil {
		return err
	}
	launchers, _ := filepath.Glob(filepath.Join(verDir, "cursor-agent*"))
	if len(launchers) == 0 {
		return fmt.Errorf("版本包里没有 cursor-agent 启动器")
	}
	for _, f := range launchers {
		if err := copyFile(f, filepath.Join(dir, filepath.Base(f))); err != nil {
			return err
		}
	}
	return nil
}

func httpText(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s：HTTP %d", url, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return string(b), err
}

// downloadUnzip 把 zip 下载到临时文件再解压到 dst（dst 先清空）。
func downloadUnzip(ctx context.Context, url, dst string, out io.Writer) error {
	fmt.Fprintf(out, "下载 %s\n", url)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载失败：HTTP %d", resp.StatusCode)
	}
	f, err := os.CreateTemp("", "aranea-cli-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	n, err := io.Copy(f, io.TeeReader(resp.Body, &progress{out: out, total: resp.ContentLength}))
	f.Close()
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "已下载 %.1f MB，解压到 %s\n", float64(n)/(1<<20), dst)
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	return unzip(f.Name(), dst)
}

// progress 每下载 10MB 往安装日志写一行，免得慢网下界面看着像卡住。
type progress struct {
	out         io.Writer
	total, done int64
	next        int64
}

func (p *progress) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	if p.done >= p.next {
		if p.total > 0 {
			fmt.Fprintf(p.out, "  %.0f / %.0f MB\n", float64(p.done)/(1<<20), float64(p.total)/(1<<20))
		} else {
			fmt.Fprintf(p.out, "  %.0f MB\n", float64(p.done)/(1<<20))
		}
		p.next = p.done + 10<<20
	}
	return len(b), nil
}

func unzip(src, dst string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, zf := range r.File {
		target := filepath.Join(dst, zf.Name)
		if !strings.HasPrefix(target, filepath.Clean(dst)+string(os.PathSeparator)) {
			return fmt.Errorf("压缩包里有越界路径：%s", zf.Name)
		}
		if zf.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := extractFile(zf, target); err != nil {
			return err
		}
	}
	return nil
}

func extractFile(zf *zip.File, target string) error {
	rc, err := zf.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	w, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, zf.Mode()|0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, rc); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}

// swapDir 用 src 替换 dst：旧目录先挪到 .old 再删（在跑的 exe 挪不走时报错，旧版保持可用）。
func swapDir(src, dst string) error {
	old := dst + ".old"
	_ = os.RemoveAll(old)
	if _, err := os.Stat(dst); err == nil {
		if err := os.Rename(dst, old); err != nil {
			return fmt.Errorf("旧版本正在使用，先关掉用它的终端再装：%w", err)
		}
	}
	if err := os.Rename(src, dst); err != nil {
		_ = os.Rename(old, dst)
		return err
	}
	_ = os.RemoveAll(old)
	return nil
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o755)
}
