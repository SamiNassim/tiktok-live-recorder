package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"tiktok-live-recorder/internal/monitor"
	"tiktok-live-recorder/internal/state"
	"tiktok-live-recorder/internal/tiktok"
)

func TestResolveLanguage(t *testing.T) {
	for _, tc := range []struct {
		choice, preferred, want string
	}{
		{"", "", "en"},
		{"", "fr-FR ta-SG", "en"},
		{"", "en-HK zh-TW", "en"},
		{"", "fr-FR zh-SG en", "zh"},
		{"", "zh", "zh"},
		{"", "zh_CN.UTF-8", "zh"},
		{"", "zh-MY", "zh"},
		{"", "zh-TW", "zh-Hant"},
		{"", "zh-HK", "zh-Hant"},
		{"", "zh-MO", "zh-Hant"},
		{"", "zh-Hans-TW", "zh"},
		{"", "ZH_hAnT_sG", "zh-Hant"},
		{"", "cmn-Hans", "zh"},
		{"", "yue", "zh-Hant"},
		{"", "yue-CN", "zh"},
		{"", "nan", "zh-Hant"},
		{"", "zh-CN-u-rg-twzzzz", "zh"},
		{"", "zh-TW-x-hans", "zh-Hant"},
		{"en", "zh-CN", "en"},
		{"zh", "zh-Hant", "zh"},
		{"zh-Hant", "en-US", "zh-Hant"},
	} {
		if got := resolveLanguage(tc.choice, strings.Fields(tc.preferred)); got != tc.want {
			t.Errorf("choice %q, preferences %q: got %q, want %q", tc.choice, tc.preferred, got, tc.want)
		}
	}
}

func TestLanguageDetectionSavedOnce(t *testing.T) {
	for preferred, want := range map[string]string{"fr": "en", "zh-SG": "zh", "zh-HK": "zh-Hant"} {
		t.Run(preferred, func(t *testing.T) {
			a := accountFixture(t)
			cfg := a.store.Config()
			if err := a.initializeLanguage([]string{preferred}); err != nil {
				t.Fatal(err)
			}
			cfg.Language = want
			if a.language != want || a.cfg != cfg || a.store.Config() != cfg || a.unsavedSettings() {
				t.Fatal("first launch should persist only the detected language")
			}
			store, err := state.Open(a.store.Directory())
			if err != nil {
				t.Fatal(err)
			}
			next := newApplication(store, a.log)
			t.Cleanup(next.cancel)
			if err := next.initializeLanguage([]string{"zh-TW", "en"}); err != nil || next.language != want || store.Config() != cfg {
				t.Fatal("a later launch replaced the saved language", err)
			}
		})
	}
}

func TestLanguageDetectionSaveFailureCanBeRetried(t *testing.T) {
	a := accountFixture(t)
	file := filepath.Join(a.store.Directory(), "config.json")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0700); err != nil {
		t.Fatal(err)
	}
	if err := a.initializeLanguage([]string{"zh-HK"}); err == nil {
		t.Fatal("failed write went unnoticed")
	}
	if a.language != "zh-Hant" || a.cfg.Language != "zh-Hant" || a.store.Config().Language != "" || !a.unsavedSettings() {
		t.Fatal("failed write should leave the detected language selected and unsaved")
	}
}

func TestNativeLanguageSettingAppliesOnlyAfterSave(t *testing.T) {
	a := accountFixture(t)
	a.cfg.FFmpegPath = filepath.Join(t.TempDir(), "missing-ffmpeg")
	if err := a.store.SaveConfig(a.cfg); err != nil {
		t.Fatal(err)
	}
	if err := a.initializeLanguage([]string{"en-US"}); err != nil {
		t.Fatal(err)
	}
	a.engine = monitor.New(a.store, a.log)
	t.Cleanup(a.engine.Close)
	a.page = "settings"
	tt := ui.NewTester(a.view, 1050, 650)
	current := "English"
	for _, tc := range []struct{ label, language, heading, saved string }{
		{"简体中文", "zh", "语言 / Language", "设置已保存"},
		{"繁體中文", "zh-Hant", "語言 / Language", "設定已儲存"},
		{"English", "en", "Language / 语言", "Settings saved"},
	} {
		previous := a.language
		control, ok := tt.Find(current)
		viewport, _ := tt.Find(a.tr("Settings sections"))
		if !ok || control.X+control.W > 1050 {
			t.Fatal("missing or clipped language selector", current, control)
		}
		a.settingsScroll.Y += control.Y - viewport.Y - 150
		tt.Frame()
		if err := tt.Click(current); err != nil {
			t.Fatal(err)
		}
		for _, option := range []string{"English", "简体中文", "繁體中文"} {
			if !tt.HasText(option) {
				t.Fatal("missing language option", option)
			}
		}
		if err := tt.Click(tc.label); err != nil {
			t.Fatal(err)
		}
		if a.cfg.Language != tc.language || a.language != previous || a.store.Config().Language != previous || !a.unsavedSettings() {
			t.Fatal("editing the language should change only the draft")
		}
		cfg := a.settingsConfig()
		cfg.PollSeconds = 1
		if err := a.saveSettings(cfg); err == nil || a.language != previous || a.store.Config().Language != previous {
			t.Fatal("invalid settings changed the language")
		}
		if err := a.saveSettings(a.settingsConfig()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.language != tc.language || a.unsavedSettings() || !tt.HasText(tc.heading) || !tt.HasText(tc.saved) {
			t.Fatal("saved language was not applied", tc.language)
		}
		store, err := state.Open(a.store.Directory())
		if err != nil || store.Config().Language != tc.language {
			t.Fatal("language was not persisted", err)
		}
		current = tc.label
	}
}

func TestChineseNativeViews(t *testing.T) {
	for _, tc := range []struct {
		language, filter, offline, pauseRecording, pauseMonitoring, add, custom, paste, settings, guest string
	}{
		{"zh", "所有状态", "未开播", "暂停录制", "暂停监测", "+  添加主播", "自定义名称", "粘贴", "设置", "访客模式"},
		{"zh-Hant", "所有狀態", "未開播", "暫停錄製", "暫停監測", "+  新增主播", "自訂名稱", "貼上", "設定", "訪客模式"},
	} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(tc.language+"/"+theme, func(t *testing.T) {
				a := accountFixture(t)
				a.seedPreview()
				a.language, a.cfg.Language, a.cfg.Theme = tc.language, tc.language, theme
				tt := ui.NewTester(a.view, 1050, 650)
				tt.SetLocale(tc.language)
				click := func(label string) {
					t.Helper()
					if err := tt.Click(label); err != nil {
						t.Fatal(err)
					}
				}
				if !tt.HasText("主播") || !tt.HasText(tc.guest) || !tt.HasText("●  "+tc.offline) {
					t.Fatal("missing translated navigation, account or status")
				}
				if button, ok := tt.Find(tc.add); !ok || button.X+button.W > 1050 {
					t.Fatal("missing or clipped add button", button)
				}
				click(tc.filter)
				click(tc.offline)
				if a.status != "Offline" || len(a.streamerRows()) != 2 {
					t.Fatal("localized status did not filter by its original value")
				}
				click("Demo creator 03 的操作")
				if !slices.Contains(tt.Menu(), tc.pauseRecording) || !slices.Contains(tt.Menu(), tc.pauseMonitoring) {
					t.Fatal("missing independent pause actions", tt.Menu())
				}
				tt.CloseMenu()
				click(tc.add)
				input, ok := tt.Find(tc.custom)
				if !ok {
					t.Fatal("custom name input missing")
				}
				tt.RightClickAt(input.X+10, input.Y+input.H/2)
				if !slices.Contains(tt.Menu(), tc.paste) {
					t.Fatal("native edit menu uses the wrong script", tt.Menu())
				}
				tt.CloseMenu()
				click("取消")
				click(a.tr("Logs"))
				click(a.tr("Recordings"))
				click(tc.settings)
				if a.page != "settings" || !tt.HasText(a.tr("TikTok account")) || !tt.HasText(a.trContext("settings", "Recording")) {
					t.Fatal("missing translated settings")
				}
				click("主播")
				if a.status != "Offline" || a.page != "streamers" {
					t.Fatal("navigation changed the filter")
				}
			})
		}
	}
}

func TestChineseValuesAndFormatting(t *testing.T) {
	for _, lang := range []string{"zh", "zh-Hant"} {
		t.Run(lang, func(t *testing.T) {
			a := accountFixture(t)
			a.language = lang
			a.splitMode = "By duration"
			tt := ui.NewTester(a.splitSettings, 720, 440)
			for _, label := range []string{"30 minutes", "1 hour", "By duration", "By file size"} {
				if err := tt.Click(a.tr(label)); err != nil {
					t.Fatal(err)
				}
				if label == "1 hour" && a.settingsConfig().SplitMinutes != 60 {
					t.Fatal("incorrect split interval")
				}
			}
			if a.splitMode != "By file size" || a.settingsConfig().SplitBytes != 2*state.BytesPerGB {
				t.Fatal("incorrect split size")
			}
			if a.timestamp(time.Time{}) != "—" || a.timestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)) != "01月02日 03:04:05" || a.duration(61*time.Second) != "1分01秒" {
				t.Fatal("incorrect date or duration")
			}
			if got := a.tr("%s is live. Your recording has started.", "Live"); !strings.HasPrefix(got, "Live ") {
				t.Fatal("streamer name changed", got)
			}
			if a.errorText(tiktok.ErrSessionExpired.Error()) == tiktok.ErrSessionExpired.Error() || a.errorText("Unknown error 50%") != "Unknown error 50%" {
				t.Fatal("error translation or fallback failed")
			}
		})
	}
}

// A missing or changed format verb can silently drop a name, path or count.
// Check both catalogs and literal messages in the native views.
func TestChineseCatalogs(t *testing.T) {
	verbs := regexp.MustCompile(`%[0-9.]*[a-zA-Z%]`)
	for lang, messages := range translations {
		if len(messages) != len(translations["zh"]) {
			t.Errorf("%s has a different number of messages", lang)
		}
		for source, text := range messages {
			if _, ok := translations["zh"][source]; !ok || strings.TrimSpace(text) == "" {
				t.Errorf("%s has an unknown or empty entry for %q", lang, source)
			}
			if !slices.Equal(verbs.FindAllString(source, -1), verbs.FindAllString(text, -1)) {
				t.Errorf("%s changes format verbs in %q", lang, source)
			}
		}
	}
	check := func(key string) {
		if key != "" && translations["zh"][key] == "" && !slices.Contains([]string{"ERROR", "WARN", "INFO", "DEBUG"}, key) {
			t.Errorf("missing translation for %q", key)
		}
	}
	literal := func(expr ast.Expr) string {
		if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			text, _ := strconv.Unquote(lit.Value)
			return text
		}
		return ""
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(tree, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			method, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch method.Sel.Name {
			case "tr":
				check(literal(call.Args[0]))
			case "trContext":
				check(literal(call.Args[0]) + "|" + literal(call.Args[1]))
			case "selectOption":
				if options, ok := call.Args[2].(*ast.CompositeLit); ok {
					for _, option := range options.Elts {
						check(literal(option))
					}
				}
			}
			return true
		})
	}
}
