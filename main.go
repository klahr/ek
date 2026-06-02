package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const version = "0.4.1"

// Styles use ANSI base colors (0-15) so they map to the user's terminal
// palette. The cursor uses reverse video, letting the terminal pick the
// inversion that matches its theme.
var (
	dirStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("4")).Bold(true) // blue
	fileStyle   = lipgloss.NewStyle()                                            // default fg
	cursorStyle = lipgloss.NewStyle().Reverse(true)
	headerStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Bold(true) // green
	pathStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))            // cyan
	helpStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("8")).Faint(true)
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("1")) // red
)

// Nerd-font glyphs. Codepoints are in the Nerd Fonts private-use area —
// requires a patched font in the terminal.
const (
	nfFolder      = "" // nf-fa-folder
	nfFolderOpen  = "" // nf-fa-folder_open
	nfFileDefault = "" // nf-fa-file_text
	nfLock        = "" // nf-fa-lock
	nfImage       = "" // nf-fa-file_image_o
	nfArchive     = "" // nf-fa-file_archive_o
	nfGit         = "" // nf-fa-git
)

var fileIconByName = map[string]string{
	"Dockerfile":     "", // nf-dev-docker
	"Makefile":       "", // nf-seti-makefile
	"LICENSE":        nfLock,
	"README":         "", // nf-oct-book
	"README.md":      "",
	".gitignore":     nfGit,
	".gitattributes": nfGit,
	".gitmodules":    nfGit,
	"go.mod":         "", // nf-seti-go
	"go.sum":         "",
}

var fileIconByExt = map[string]string{
	".go":   "", // nf-seti-go
	".py":   "", // nf-seti-python
	".js":   "", // nf-seti-javascript
	".jsx":  "", // nf-dev-react
	".ts":   "", // nf-seti-typescript
	".tsx":  "",
	".rs":   "", // nf-seti-rust
	".md":   "", // nf-seti-markdown
	".json": "", // nf-seti-json
	".yml":  "", // nf-seti-yml
	".yaml": "",
	".toml": "", // nf-seti-config
	".sh":   "", // nf-oct-terminal
	".bash": "",
	".zsh":  "",
	".fish": "",
	".html": "", // nf-seti-html
	".htm":  "",
	".css":  "", // nf-seti-css
	".scss": "", // nf-seti-sass
	".sass": "",
	".c":    "", // nf-seti-c
	".h":    "",
	".cpp":  "", // nf-seti-cpp
	".hpp":  "",
	".cc":   "",
	".java": "", // nf-dev-java
	".rb":   "", // nf-dev-ruby
	".php":  "", // nf-seti-php
	".lua":  "", // nf-seti-lua
	".sql":  "", // nf-fa-database (close enough)
	".vim":  "", // nf-dev-vim
	".lock": nfLock,
	".png":  nfImage,
	".jpg":  nfImage,
	".jpeg": nfImage,
	".gif":  nfImage,
	".svg":  nfImage,
	".webp": nfImage,
	".zip":  nfArchive,
	".tar":  nfArchive,
	".gz":   nfArchive,
	".bz2":  nfArchive,
	".xz":   nfArchive,
	".7z":   nfArchive,
	".pdf":  "", // nf-fa-file_pdf_o
	".mp3":  "", // nf-fa-file_audio_o
	".wav":  "",
	".flac": "",
	".mp4":  "", // nf-fa-file_video_o
	".mkv":  "",
	".webm": "",
	".txt":  nfFileDefault,
	".log":  "", // nf-fa-file_text
}

func iconForFile(name string) string {
	if icon, ok := fileIconByName[name]; ok {
		return icon
	}
	ext := strings.ToLower(filepath.Ext(name))
	if icon, ok := fileIconByExt[ext]; ok {
		return icon
	}
	return nfFileDefault
}

type node struct {
	path     string
	name     string
	isDir    bool
	size     int64
	mode     os.FileMode
	depth    int
	parent   *node
	children []*node
	expanded bool
	loaded   bool
}

func (n *node) load(showHidden bool) error {
	if n.loaded {
		return nil
	}
	entries, err := os.ReadDir(n.path)
	if err != nil {
		return err
	}
	var kids []*node
	for _, e := range entries {
		if !showHidden && strings.HasPrefix(e.Name(), ".") {
			continue
		}
		var size int64
		var mode os.FileMode
		if info, err := e.Info(); err == nil {
			size = info.Size()
			mode = info.Mode()
		}
		kids = append(kids, &node{
			path:   filepath.Join(n.path, e.Name()),
			name:   e.Name(),
			isDir:  e.IsDir(),
			size:   size,
			mode:   mode,
			depth:  n.depth + 1,
			parent: n,
		})
	}
	sort.SliceStable(kids, func(i, j int) bool {
		if kids[i].isDir != kids[j].isDir {
			return kids[i].isDir
		}
		return strings.ToLower(kids[i].name) < strings.ToLower(kids[j].name)
	})
	n.children = kids
	n.loaded = true
	return nil
}

type model struct {
	root       *node
	rows       []*node
	cursor     int
	offset     int
	width      int
	height     int
	showHidden bool
	msg        string
	msgIsErr   bool
	gPending   bool

	// Tree filter state. When filtering is true the bottom prompt accepts
	// keystrokes that edit filter; when filter is non-empty the tree is
	// narrowed to matching names and their ancestors.
	filtering bool
	filter    string

	// Search modal state.
	searching    bool
	query        string
	queryID      int
	results      []rgHit
	searchCursor int
	searchOffset int
	searchStatus string
}

type rgHit struct {
	path string // relative to root
	line int
	col  int
	text string
}

type searchTickMsg struct {
	id    int
	query string
}

type rgResultMsg struct {
	id   int
	hits []rgHit
	err  error
}

func newModel(root string) (model, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return model{}, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return model{}, err
	}
	if !info.IsDir() {
		return model{}, fmt.Errorf("%s is not a directory", abs)
	}
	r := &node{path: abs, name: filepath.Base(abs), isDir: true, size: info.Size(), mode: info.Mode(), expanded: true}
	if err := r.load(false); err != nil {
		return model{}, err
	}
	m := model{root: r}
	m.rebuildRows()
	return m, nil
}

func (m *model) rebuildRows() {
	m.rows = m.rows[:0]
	if m.filter != "" {
		m.buildFilteredRows()
	} else {
		var walk func(*node)
		walk = func(n *node) {
			m.rows = append(m.rows, n)
			if n.isDir && n.expanded {
				for _, c := range n.children {
					walk(c)
				}
			}
		}
		walk(m.root)
	}
	if m.cursor >= len(m.rows) {
		m.cursor = len(m.rows) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

// buildFilteredRows walks the loaded tree, ignoring expanded state, and keeps
// the root plus any node that matches the filter or has a matching descendant.
// Ancestors of matches are retained so the tree structure stays legible.
func (m *model) buildFilteredRows() {
	var walk func(*node)
	walk = func(n *node) {
		m.rows = append(m.rows, n)
		if n.isDir {
			for _, c := range n.children {
				if m.subtreeMatches(c) {
					walk(c)
				}
			}
		}
	}
	walk(m.root)
}

// matchesFilter reports whether n's name contains the filter (case-insensitive).
func (m *model) matchesFilter(n *node) bool {
	return strings.Contains(strings.ToLower(n.name), strings.ToLower(m.filter))
}

// subtreeMatches reports whether n or any of its loaded descendants matches.
func (m *model) subtreeMatches(n *node) bool {
	if m.matchesFilter(n) {
		return true
	}
	if n.isDir {
		return slices.ContainsFunc(n.children, m.subtreeMatches)
	}
	return false
}

// cursorToFirstMatch parks the cursor on the first row that matches the filter
// (skipping the root), falling back to the top when nothing matches.
func (m *model) cursorToFirstMatch() {
	for i, r := range m.rows {
		if r != m.root && m.matchesFilter(r) {
			m.cursor = i
			m.ensureVisible()
			return
		}
	}
	m.cursor = 0
	m.ensureVisible()
}

// clampOffset scrolls offset so cursor stays within a viewport of height h.
func clampOffset(offset, cursor, h int) int {
	if h <= 0 {
		return offset
	}
	if cursor < offset {
		offset = cursor
	}
	if cursor >= offset+h {
		offset = cursor - h + 1
	}
	if offset < 0 {
		return 0
	}
	return offset
}

func (m *model) ensureVisible() {
	m.offset = clampOffset(m.offset, m.cursor, m.viewportHeight())
}

func (m model) viewportHeight() int {
	return max(1, m.height-4) // header + blank + blank + help
}

type spawnFinishedMsg struct{ err error }

// spawnTerminal opens a new terminal window with `cwd` as its working
// directory. If `innerCmd` is non-empty, the terminal runs that command;
// otherwise the user is dropped at a shell.
//
// The terminal binary is taken from $TERM (with $SHELL as a backstop). If
// that resolves to an executable (e.g. $TERM=alacritty, $TERM=kitty), it is
// spawned detached. If it doesn't (e.g. $TERM=xterm-256color), we fall back
// to running the command in the current TTY via tea.ExecProcess.
func spawnTerminal(cwd string, innerCmd []string) tea.Cmd {
	candidate := os.Getenv("TERM")
	if candidate == "" {
		candidate = os.Getenv("SHELL")
	}
	if path, err := exec.LookPath(candidate); err == nil {
		args := terminalArgs(filepath.Base(path), innerCmd)
		c := exec.Command(path, args...)
		c.Dir = cwd
		c.Stdin, c.Stdout, c.Stderr = nil, nil, nil
		if err := c.Start(); err != nil {
			return func() tea.Msg { return spawnFinishedMsg{err} }
		}
		go func() { _ = c.Wait() }()
		return nil
	}

	// Fallback: no terminal binary available — run inline.
	var c *exec.Cmd
	if len(innerCmd) > 0 {
		c = exec.Command(innerCmd[0], innerCmd[1:]...)
	} else {
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/sh"
		}
		c = exec.Command(shell)
	}
	c.Dir = cwd
	return tea.ExecProcess(c, func(err error) tea.Msg { return spawnFinishedMsg{err} })
}

// terminalArgs adapts inner-command invocation to the quirks of a few common
// terminal emulators. Most accept `-e CMD…`; gnome-terminal and friends use
// `-- CMD…`; wezterm needs `start --`; kitty accepts the command bare.
func terminalArgs(base string, inner []string) []string {
	if len(inner) == 0 {
		return nil
	}
	switch base {
	case "gnome-terminal", "mate-terminal", "xfce4-terminal", "tilix":
		return append([]string{"--"}, inner...)
	case "wezterm":
		return append([]string{"start", "--"}, inner...)
	case "kitty":
		return inner
	default:
		return append([]string{"-e"}, inner...)
	}
}

const searchDebounce = 150 * time.Millisecond
const maxResults = 500

// runRipgrep executes ripgrep and streams stdout line-by-line, stopping as
// soon as maxResults hits have been collected. Streaming keeps memory
// bounded regardless of how much output rg would produce — critical when
// searching a tree like $HOME with no .gitignore. The process is killed
// when we stop reading, so rg can't accumulate work after we have enough.
func runRipgrep(id int, dir, query string, hidden bool) tea.Cmd {
	return func() tea.Msg {
		args := []string{
			"--color=never",
			"--no-heading",
			"--smart-case",
			"--vimgrep",
			"--max-count=50",
			"--max-filesize=1M",
			"--no-messages",
		}
		if hidden {
			args = append(args, "--hidden")
		}
		args = append(args, "--", query)
		c := exec.Command("rg", args...)
		c.Dir = dir
		c.Stderr = nil // discard to /dev/null

		stdout, err := c.StdoutPipe()
		if err != nil {
			return rgResultMsg{id: id, err: err}
		}
		if err := c.Start(); err != nil {
			return rgResultMsg{id: id, err: err}
		}

		hits := make([]rgHit, 0, 64)
		truncated := false
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 256*1024) // allow long match lines
		for sc.Scan() {
			if h, ok := parseRgVimgrepLine(sc.Text()); ok {
				hits = append(hits, h)
				if len(hits) >= maxResults {
					truncated = true
					break
				}
			}
		}
		// Force rg to stop and reap, regardless of why we stopped reading.
		_ = c.Process.Kill()
		_ = c.Wait()
		// A scan error (e.g. an over-long line) only matters when we drained
		// the stream ourselves and got nothing; partial hits are kept as-is.
		if err := sc.Err(); err != nil && !truncated && len(hits) == 0 {
			return rgResultMsg{id: id, err: err}
		}
		return rgResultMsg{id: id, hits: hits}
	}
}

// parseRgVimgrepLine parses one `rg --vimgrep` line: file:line:col:text.
// Paths containing colons would be misparsed; unusual on Linux/macOS.
func parseRgVimgrepLine(line string) (rgHit, bool) {
	if line == "" {
		return rgHit{}, false
	}
	parts := strings.SplitN(line, ":", 4)
	if len(parts) < 4 {
		return rgHit{}, false
	}
	ln, err1 := strconv.Atoi(parts[1])
	col, err2 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil {
		return rgHit{}, false
	}
	return rgHit{path: parts[0], line: ln, col: col, text: parts[3]}, true
}

// openEditor opens `file` in $EDITOR in a new terminal window. If line > 0 it
// is passed as a +<N> argument, which most CLI editors (vi/vim/nvim/nano/
// emacs/helix) accept as an initial line number.
func openEditor(file string, line int) tea.Cmd {
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = "vi"
	}
	parts := strings.Fields(editor)
	if line > 0 {
		parts = append(parts, fmt.Sprintf("+%d", line))
	}
	parts = append(parts, filepath.Base(file))
	return spawnTerminal(filepath.Dir(file), parts)
}

// pagerCommand returns the user's pager from $PAGER, split into command and
// arguments, defaulting to `less -R` (the -R lets ANSI colour from a
// syntax-highlighting $PAGER pass through). The first element is the binary,
// suitable for exec.LookPath.
func pagerCommand() []string {
	if p := strings.Fields(os.Getenv("PAGER")); len(p) > 0 {
		return p
	}
	return []string{"less", "-R"}
}

// openPager opens file in the given pager command, suspending the TUI and
// reusing ek's terminal until the pager exits. A pager is a transient,
// read-only peek, so — unlike $EDITOR, which gets its own window — it runs
// inline via tea.ExecProcess, which restores the alt-screen on return.
func openPager(pager []string, file string) tea.Cmd {
	args := append(append([]string{}, pager[1:]...), file)
	c := exec.Command(pager[0], args...)
	return tea.ExecProcess(c, func(err error) tea.Msg { return spawnFinishedMsg{err} })
}

// osOpenCommand returns the OS default-application launcher and its arguments
// for opening path: xdg-open on Linux/BSD, open on macOS, rundll32 on Windows.
// The returned name is suitable for exec.LookPath, so callers can check the
// launcher is present before spawning.
func osOpenCommand(path string) (string, []string) {
	switch runtime.GOOS {
	case "darwin":
		return "open", []string{path}
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", path}
	default:
		return "xdg-open", []string{path}
	}
}

// openWith hands `path` to the OS's default-application launcher, detached
// from the TUI. On a directory this opens the file manager; on a file,
// whatever program is associated with its type (e.g. an image in Krita). The
// launcher returns immediately, so the GUI app's lifetime is independent of ek.
func openWith(path string) tea.Cmd {
	return func() tea.Msg {
		name, args := osOpenCommand(path)
		c := exec.Command(name, args...)
		c.Stdin, c.Stdout, c.Stderr = nil, nil, nil
		if err := c.Start(); err != nil {
			return spawnFinishedMsg{err}
		}
		go func() { _ = c.Wait() }()
		return nil
	}
}

// clipboardCommand returns the clipboard-copy utility and its arguments for the
// current platform — each reads the text to copy from stdin: pbcopy on macOS,
// clip on Windows, and the first available of wl-copy / xclip / xsel on
// Linux/BSD. ok is false when no known utility is found in PATH, letting the
// caller surface an install hint instead of spawning a doomed process.
func clipboardCommand() (name string, args []string, ok bool) {
	switch runtime.GOOS {
	case "darwin":
		return "pbcopy", nil, true
	case "windows":
		return "clip", nil, true
	default:
		candidates := []struct {
			name string
			args []string
		}{
			{"wl-copy", nil},
			{"xclip", []string{"-selection", "clipboard"}},
			{"xsel", []string{"--clipboard", "--input"}},
		}
		for _, c := range candidates {
			if _, err := exec.LookPath(c.name); err == nil {
				return c.name, c.args, true
			}
		}
		return "", nil, false
	}
}

type clipCopiedMsg struct {
	path string
	err  error
}

// copyToClipboard feeds text to the clipboard utility via stdin, reporting the
// outcome as a clipCopiedMsg so the UI can confirm or show the failure.
func copyToClipboard(name string, args []string, text string) tea.Cmd {
	return func() tea.Msg {
		c := exec.Command(name, args...)
		c.Stdin = strings.NewReader(text)
		if err := c.Run(); err != nil {
			return clipCopiedMsg{path: text, err: err}
		}
		return clipCopiedMsg{path: text}
	}
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.ensureVisible()
		return m, nil
	case spawnFinishedMsg:
		if msg.err != nil {
			m.msg = msg.err.Error()
			m.msgIsErr = true
		}
		return m, nil
	case clipCopiedMsg:
		if msg.err != nil {
			m.msg = "copy failed: " + msg.err.Error()
			m.msgIsErr = true
		} else {
			m.msg = "copied " + displayPath(msg.path)
			m.msgIsErr = false
		}
		return m, nil
	case searchTickMsg:
		if !m.searching || msg.id != m.queryID || msg.query != m.query {
			return m, nil
		}
		return m, runRipgrep(msg.id, m.root.path, msg.query, m.showHidden)
	case rgResultMsg:
		if msg.id != m.queryID {
			return m, nil // stale
		}
		if msg.err != nil {
			m.searchStatus = "rg: " + msg.err.Error()
			m.results = nil
			return m, nil
		}
		m.results = msg.hits
		m.searchCursor = 0
		m.searchOffset = 0
		switch len(msg.hits) {
		case 0:
			m.searchStatus = "no matches"
		case maxResults:
			m.searchStatus = fmt.Sprintf("≥%d matches (truncated)", maxResults)
		default:
			m.searchStatus = fmt.Sprintf("%d matches", len(msg.hits))
		}
		return m, nil
	case tea.KeyMsg:
		return m.onKey(msg)
	}
	return m, nil
}

func (m model) onKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.searching {
		return m.onSearchKey(msg)
	}
	if m.filtering {
		return m.onFilterKey(msg)
	}
	m.msg = ""
	m.msgIsErr = false
	key := msg.String()

	if m.gPending {
		m.gPending = false
		if key == "g" {
			m.cursor = 0
			m.ensureVisible()
			return m, nil
		}
	}

	switch key {
	case "q", "ctrl+c":
		return m, tea.Quit

	case "j", "down":
		if m.cursor < len(m.rows)-1 {
			m.cursor++
		}
		m.ensureVisible()

	case "k", "up":
		if m.cursor > 0 {
			m.cursor--
		}
		m.ensureVisible()

	case "ctrl+d":
		m.cursor += m.viewportHeight() / 2
		if m.cursor >= len(m.rows) {
			m.cursor = len(m.rows) - 1
		}
		m.ensureVisible()

	case "ctrl+u":
		m.cursor -= m.viewportHeight() / 2
		if m.cursor < 0 {
			m.cursor = 0
		}
		m.ensureVisible()

	case "g":
		m.gPending = true

	case "G":
		m.cursor = len(m.rows) - 1
		m.ensureVisible()

	case "h", "left":
		return m.collapseOrParent(), nil

	case "l", "right":
		return m.expandOrDescend(), nil

	case " ":
		return m.toggle(), nil

	case ".":
		return m.setRootToSelection(), nil

	case "H":
		m.showHidden = !m.showHidden
		m.reload(m.root)
		m.rebuildRows()
		m.ensureVisible()

	case "r":
		m.reload(m.root)
		m.rebuildRows()
		m.ensureVisible()

	case "ctrl+f":
		if _, err := exec.LookPath("rg"); err != nil {
			m.msg = "ripgrep (rg) not found in PATH"
			m.msgIsErr = true
			return m, nil
		}
		m.searching = true
		m.query = ""
		m.results = nil
		m.searchCursor = 0
		m.searchOffset = 0
		m.searchStatus = ""
		m.msg = ""

	case "/":
		m.filtering = true

	case "esc":
		if m.filter != "" || m.filtering {
			m.filtering = false
			m.filter = ""
			m.rebuildRows()
			m.ensureVisible()
		}

	case "backspace":
		return m.goUp(), nil

	case "p":
		if len(m.rows) == 0 {
			return m, nil
		}
		n := m.rows[m.cursor]
		if n.isDir {
			m.msg = "nothing to preview — that's a directory"
			m.msgIsErr = false
			return m, nil
		}
		pager := pagerCommand()
		if _, err := exec.LookPath(pager[0]); err != nil {
			m.msg = pager[0] + " not found in PATH"
			m.msgIsErr = true
			return m, nil
		}
		return m, openPager(pager, n.path)

	case "y":
		if len(m.rows) == 0 {
			return m, nil
		}
		name, args, ok := clipboardCommand()
		if !ok {
			m.msg = "no clipboard utility found (install wl-clipboard, xclip, or xsel)"
			m.msgIsErr = true
			return m, nil
		}
		return m, copyToClipboard(name, args, m.rows[m.cursor].path)

	case "o":
		if len(m.rows) == 0 {
			return m, nil
		}
		path := m.rows[m.cursor].path
		opener, _ := osOpenCommand(path)
		if _, err := exec.LookPath(opener); err != nil {
			m.msg = opener + " not found in PATH"
			m.msgIsErr = true
			return m, nil
		}
		return m, openWith(path)

	case "enter":
		if len(m.rows) == 0 {
			return m, nil
		}
		n := m.rows[m.cursor]
		if n.isDir {
			return m, spawnTerminal(n.path, nil)
		}
		return m, openEditor(n.path, 0)
	}

	return m, nil
}

func (m model) onSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		m.searching = false
		m.query = ""
		m.results = nil
		m.searchStatus = ""
		return m, nil

	case tea.KeyEnter:
		if m.searchCursor < 0 || m.searchCursor >= len(m.results) {
			return m, nil
		}
		hit := m.results[m.searchCursor]
		m.searching = false
		m.query = ""
		m.results = nil
		m.searchStatus = ""
		return m, openEditor(filepath.Join(m.root.path, hit.path), hit.line)

	case tea.KeyUp, tea.KeyCtrlP:
		if m.searchCursor > 0 {
			m.searchCursor--
		}
		m.ensureSearchVisible()
		return m, nil

	case tea.KeyDown, tea.KeyCtrlN:
		if m.searchCursor < len(m.results)-1 {
			m.searchCursor++
		}
		m.ensureSearchVisible()
		return m, nil

	case tea.KeyPgUp:
		m.searchCursor -= m.searchViewportHeight()
		if m.searchCursor < 0 {
			m.searchCursor = 0
		}
		m.ensureSearchVisible()
		return m, nil

	case tea.KeyPgDown:
		m.searchCursor += m.searchViewportHeight()
		if m.searchCursor >= len(m.results) {
			m.searchCursor = max(0, len(m.results)-1)
		}
		m.ensureSearchVisible()
		return m, nil

	case tea.KeyBackspace, tea.KeyDelete:
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
			return m.scheduleSearch()
		}
		return m, nil

	case tea.KeySpace:
		m.query += " "
		return m.scheduleSearch()

	case tea.KeyRunes:
		m.query += string(msg.Runes)
		return m.scheduleSearch()
	}
	return m, nil
}

// onFilterKey edits the tree filter live. Runes extend the query and rebuild
// the (narrowed) tree; arrows navigate the filtered rows; enter keeps the
// filter applied and returns to normal navigation; esc clears it.
func (m model) onFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		m.filtering = false
		m.filter = ""
		m.rebuildRows()
		m.ensureVisible()
		return m, nil

	case tea.KeyEnter:
		m.filtering = false
		return m, nil

	case tea.KeyUp, tea.KeyCtrlP:
		if m.cursor > 0 {
			m.cursor--
		}
		m.ensureVisible()
		return m, nil

	case tea.KeyDown, tea.KeyCtrlN:
		if m.cursor < len(m.rows)-1 {
			m.cursor++
		}
		m.ensureVisible()
		return m, nil

	case tea.KeyBackspace, tea.KeyDelete:
		if r := []rune(m.filter); len(r) > 0 {
			m.filter = string(r[:len(r)-1])
			m.rebuildRows()
			m.cursorToFirstMatch()
		}
		return m, nil

	case tea.KeySpace:
		m.filter += " "
		m.rebuildRows()
		m.cursorToFirstMatch()
		return m, nil

	case tea.KeyRunes:
		m.filter += string(msg.Runes)
		m.rebuildRows()
		m.cursorToFirstMatch()
		return m, nil
	}
	return m, nil
}

// scheduleSearch debounces query updates and kicks off a ripgrep run. Each
// call bumps queryID so older pending ticks/results are discarded.
func (m model) scheduleSearch() (model, tea.Cmd) {
	m.queryID++
	id := m.queryID
	q := m.query
	if strings.TrimSpace(q) == "" {
		m.results = nil
		m.searchCursor = 0
		m.searchOffset = 0
		m.searchStatus = ""
		return m, nil
	}
	m.searchStatus = "searching…"
	return m, tea.Tick(searchDebounce, func(time.Time) tea.Msg {
		return searchTickMsg{id: id, query: q}
	})
}

func (m *model) ensureSearchVisible() {
	m.searchOffset = clampOffset(m.searchOffset, m.searchCursor, m.searchViewportHeight())
}

func (m model) searchViewportHeight() int {
	// Reserved rows: header(2) + blank before input(1) + input(1) + status(1) = 5
	return max(1, m.height-5)
}

func (m model) collapseOrParent() model {
	if len(m.rows) == 0 {
		return m
	}
	n := m.rows[m.cursor]
	if n == m.root {
		return m.goUp()
	}
	if n.isDir && n.expanded {
		n.expanded = false
		m.rebuildRows()
		m.ensureVisible()
		return m
	}
	if n.parent != nil {
		m.cursorToNode(n.parent)
		m.ensureVisible()
	}
	return m
}

// cursorToNode moves the cursor to target if it is currently a visible row.
func (m *model) cursorToNode(target *node) {
	for i, r := range m.rows {
		if r == target {
			m.cursor = i
			return
		}
	}
}

// loadNode loads n's children if needed, recording any error on the model.
func (m *model) loadNode(n *node) bool {
	if err := n.load(m.showHidden); err != nil {
		m.msg = err.Error()
		m.msgIsErr = true
		return false
	}
	return true
}

func (m model) expandOrDescend() model {
	if len(m.rows) == 0 {
		return m
	}
	n := m.rows[m.cursor]
	if !n.isDir {
		return m
	}
	if !m.loadNode(n) {
		return m
	}
	if !n.expanded {
		n.expanded = true
		m.rebuildRows()
	} else if len(n.children) > 0 {
		m.cursorToNode(n.children[0])
	}
	m.ensureVisible()
	return m
}

// setRootToSelection re-roots the tree at the highlighted folder (or, for a
// file, its containing directory).
func (m model) setRootToSelection() model {
	if len(m.rows) == 0 {
		return m
	}
	n := m.rows[m.cursor]
	target := n.path
	if !n.isDir {
		target = filepath.Dir(target)
	}
	if target == m.root.path {
		return m
	}
	m.reroot(target)
	return m
}

// reroot replaces the tree's root with target, resetting cursor and scroll.
// On a load error it records the error and leaves the old root in place.
func (m *model) reroot(target string) {
	r := &node{path: target, name: filepath.Base(target), isDir: true, expanded: true}
	if info, err := os.Stat(target); err == nil {
		r.size = info.Size()
		r.mode = info.Mode()
	}
	if !m.loadNode(r) {
		return
	}
	m.root = r
	m.cursor = 0
	m.offset = 0
	m.rebuildRows()
	m.ensureVisible()
}

func (m model) goUp() model {
	parent := filepath.Dir(m.root.path)
	if parent == m.root.path {
		m.msg = "already at filesystem root"
		m.msgIsErr = false
		return m
	}
	prevRootPath := m.root.path
	m.reroot(parent)
	// Park the cursor on the directory we just came from, if visible.
	for i, row := range m.rows {
		if row.path == prevRootPath {
			m.cursor = i
			break
		}
	}
	m.ensureVisible()
	return m
}

func (m model) toggle() model {
	if len(m.rows) == 0 {
		return m
	}
	n := m.rows[m.cursor]
	if !n.isDir {
		return m
	}
	if !m.loadNode(n) {
		return m
	}
	n.expanded = !n.expanded
	m.rebuildRows()
	m.ensureVisible()
	return m
}

func (m *model) reload(n *node) {
	if !n.loaded {
		return
	}
	expanded := map[string]bool{}
	var collect func(*node)
	collect = func(x *node) {
		if x.isDir && x.expanded {
			expanded[x.path] = true
			for _, c := range x.children {
				collect(c)
			}
		}
	}
	collect(n)

	n.loaded = false
	n.children = nil
	if err := n.load(m.showHidden); err != nil {
		return
	}
	var restore func(*node)
	restore = func(x *node) {
		if x.isDir && expanded[x.path] {
			x.expanded = true
			_ = x.load(m.showHidden)
			for _, c := range x.children {
				restore(c)
			}
		}
	}
	for _, c := range n.children {
		restore(c)
	}
	n.expanded = true
}

// rootLabel is the label shown for the tree's root folder: "~" when it is the
// user's home directory, otherwise ".".
func rootLabel(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && p == home {
		return "~"
	}
	return "."
}

// displayPath abbreviates the user's home directory to "~".
func displayPath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+string(os.PathSeparator)) {
		return "~" + p[len(home):]
	}
	return p
}

func (m model) View() string {
	if m.height == 0 {
		return ""
	}
	if m.searching {
		return m.viewSearch()
	}
	var b strings.Builder

	b.WriteString(pathStyle.Render(displayPath(m.root.path)))
	b.WriteString("\n\n")

	avail := m.viewportHeight()
	end := min(m.offset+avail, len(m.rows))
	// Align the perms/size column just past the widest name currently on
	// screen, so it tracks the filenames rather than the terminal edge.
	metaCol := 0
	if m.width > 0 {
		for i := m.offset; i < end; i++ {
			if w := lipgloss.Width(m.rowLeft(m.rows[i])); w > metaCol {
				metaCol = w
			}
		}
		metaCol += 2
	}
	for i := m.offset; i < end; i++ {
		b.WriteString(m.renderRow(m.rows[i], i == m.cursor, metaCol))
		b.WriteString("\n")
	}
	for i := end - m.offset; i < avail; i++ {
		b.WriteString("\n")
	}

	b.WriteString("\n")
	switch {
	case m.filtering:
		b.WriteString(pathStyle.Render("/"))
		b.WriteString(m.filter)
		b.WriteString(cursorStyle.Render(" "))
	case m.msg != "" && m.msgIsErr:
		b.WriteString(errStyle.Render(m.msg))
	case m.msg != "":
		b.WriteString(helpStyle.Render(m.msg))
	case m.filter != "":
		b.WriteString(helpStyle.Render(fmt.Sprintf("filter: %s  ·  esc clear", m.filter)))
	default:
		b.WriteString(helpStyle.Render("j/k move · h/l collapse/expand · ⌫ up · . root here · / filter · ^f rg · p page · H hidden · gg/G top/bot · space toggle · r reload · ⏎ edit/shell · o open · y copy path · q quit"))
	}
	return b.String()
}

func (m model) viewSearch() string {
	var b strings.Builder

	b.WriteString(headerStyle.Render(" search")) // nf-fa-search
	b.WriteString("  ")
	b.WriteString(pathStyle.Render(displayPath(m.root.path)))
	b.WriteString("\n\n")

	// Results, padded so the input stays anchored at the bottom.
	avail := m.searchViewportHeight()
	end := min(m.searchOffset+avail, len(m.results))
	for i := m.searchOffset; i < end; i++ {
		b.WriteString(m.renderHit(m.results[i], i == m.searchCursor))
		b.WriteString("\n")
	}
	for i := end - m.searchOffset; i < avail; i++ {
		b.WriteString("\n")
	}

	b.WriteString("\n")
	b.WriteString(pathStyle.Render("/"))
	b.WriteString(m.query)
	b.WriteString(cursorStyle.Render(" "))
	b.WriteString("\n")

	status := m.searchStatus
	if status == "" {
		status = "type to search"
	}
	b.WriteString(helpStyle.Render(status + "  ·  ⏎ open · ↑↓ navigate · ⎋ cancel"))
	return b.String()
}

func (m model) renderHit(h rgHit, selected bool) string {
	loc := fmt.Sprintf("%s:%d", h.path, h.line)
	text := strings.TrimSpace(h.text)
	const previewMax = 120
	if r := []rune(text); len(r) > previewMax {
		text = string(r[:previewMax]) + "…"
	}
	line := dirStyle.Render(loc) + "  " + fileStyle.Render(text)
	return m.highlight(line, selected)
}

// highlight renders line as the cursor row (reverse video, padded to the full
// width) when selected, otherwise unchanged.
func (m model) highlight(line string, selected bool) string {
	if !selected {
		return line
	}
	w := m.width
	if w <= 0 {
		w = lipgloss.Width(line)
	}
	return cursorStyle.Render(padRight(line, w))
}

// rowLeft renders the tree portion of a row: indentation, glyph, and name.
func (m model) rowLeft(n *node) string {
	var sb strings.Builder
	for i := 0; i < n.depth; i++ {
		sb.WriteString("  ")
	}
	var icon, label string
	switch {
	case n == m.root:
		icon, label = nfFolderOpen, rootLabel(n.path)
	case n.isDir && n.expanded:
		icon, label = nfFolderOpen, n.name
	case n.isDir:
		icon, label = nfFolder, n.name
	default:
		icon, label = iconForFile(n.name), n.name
	}
	style := fileStyle
	if n.isDir {
		style = dirStyle
	}
	sb.WriteString(style.Render(icon + "  " + label))
	return sb.String()
}

// renderRow draws one tree row. metaCol is the column at which the perms/size
// column begins — set just past the longest visible name so the metadata sits
// close to the filenames rather than against the terminal's right edge. A
// metaCol of 0 (or a terminal too narrow to fit the column) omits the metadata.
func (m model) renderRow(n *node, selected bool, metaCol int) string {
	line := m.rowLeft(n)
	if metaCol > 0 {
		meta := fileMeta(n)
		if metaCol+lipgloss.Width(meta) <= m.width {
			pad := max(1, metaCol-lipgloss.Width(line))
			line += strings.Repeat(" ", pad) + helpStyle.Render(meta)
		}
	}
	return m.highlight(line, selected)
}

// formatSize renders a byte count in a compact, right-sizable form: plain
// bytes under 1K, otherwise one decimal with a binary (1024-based) unit.
func formatSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%c", float64(n)/float64(div), "KMGTPE"[exp])
}

// fileMeta formats the trailing perms/size column for a row. Directory sizes
// are meaningless (just the directory entry's own block), so they show "-".
func fileMeta(n *node) string {
	size := "-"
	if !n.isDir {
		size = formatSize(n.size)
	}
	return fmt.Sprintf("%s %7s", n.mode.String(), size)
}

func padRight(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

func usage() {
	fmt.Println("ek — a vim-keyed tree navigator")
	fmt.Println()
	fmt.Println("Usage: ek [DIR]")
	fmt.Println()
	fmt.Println("Keys:")
	fmt.Println("  j / k         move down / up")
	fmt.Println("  h / l         collapse or jump to parent / expand or descend")
	fmt.Println("  gg / G        jump to top / bottom")
	fmt.Println("  ctrl-d/ctrl-u half page down / up")
	fmt.Println("  space         toggle directory")
	fmt.Println("  backspace     re-root to parent directory (go up one level)")
	fmt.Println("  enter         spawn a new $TERM window:")
	fmt.Println("                  on dir  → shell in that folder")
	fmt.Println("                  on file → $EDITOR <file>")
	fmt.Println("  o             open in the OS-associated program (xdg-open/open):")
	fmt.Println("                  on dir  → file manager")
	fmt.Println("                  on file → e.g. an image in Krita")
	fmt.Println("  y             copy the absolute path of the selection to the clipboard")
	fmt.Println("  .             re-root tree at the highlighted folder")
	fmt.Println("  p             page the highlighted file through $PAGER (less)")
	fmt.Println("  H             toggle hidden files")
	fmt.Println("  /             filter the current tree by name")
	fmt.Println("                  type to narrow live; ↑↓ navigate; ⏎ keeps filter; esc clears")
	fmt.Println("  ctrl-f        open the ripgrep search modal")
	fmt.Println("                  type to filter live; ↑↓ navigate; ⏎ opens at line; esc cancels")
	fmt.Println("  r             reload tree")
	fmt.Println("  q / ctrl-c    quit")
}

func main() {
	root, _ := os.Getwd()
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-h", "--help":
			usage()
			return
		case "-v", "--version":
			fmt.Println("ek", version)
			return
		default:
			root = os.Args[1]
		}
	}
	m, err := newModel(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ek:", err)
		os.Exit(1)
	}
	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "ek:", err)
		os.Exit(1)
	}
}
