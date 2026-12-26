package app

import (
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	_ "github.com/egoist/mygo/locales/zh-Hant"
	"github.com/egoist/mygo/ui"
)

var languages = []string{"en", "zh", "zh-Hant"}

// Use the first supported language. Region only helps choose the script
// for a Chinese preference, so an English preference like en-HK stays English.
func resolveLanguage(choice string, preferred []string) string {
	if slices.Contains(languages, choice) {
		return choice
	}
	for _, tag := range preferred {
		language, rest, _ := strings.Cut(i18n.Normalize(tag), "-")
		switch language {
		case "en":
			return "en"
		case "zh", "cmn", "yue", "wuu", "nan", "hak", "hsn", "gan":
			return chineseScript(language, rest)
		}
	}
	return "en"
}

func chineseScript(language, subtags string) string {
	var region string
	for part := range strings.SplitSeq(subtags, "-") {
		if len(part) == 1 {
			break // Ignore extensions and private-use subtags.
		}
		switch part {
		case "Hans":
			return "zh"
		case "Hant":
			return "zh-Hant"
		case "TW", "HK", "MO", "CN", "SG", "MY":
			region = part
		}
	}
	switch region {
	case "TW", "HK", "MO":
		return "zh-Hant"
	case "CN", "SG", "MY":
		return "zh"
	}
	if language == "yue" || language == "nan" {
		return "zh-Hant"
	}
	return "zh"
}

// Detect once, including for installations that predate the language setting.
// If saving fails, keep the selection in the form so the user can retry.
func (a *application) initializeLanguage(preferred []string) error {
	a.language = resolveLanguage(a.cfg.Language, preferred)
	if a.cfg.Language != "" {
		return nil
	}
	a.cfg.Language = a.language
	cfg := a.store.Config()
	cfg.Language = a.language
	return a.store.SaveConfig(cfg)
}

func (a *application) applyLanguage() {
	lang := resolveLanguage(a.cfg.Language, nil)
	if lang == a.language {
		return
	}
	a.language = lang
	if a.window != nil {
		mygo.App.SetLocale(lang)
		a.setMenu()
	}
}

//go:embed translations/*.json
var catalogs embed.FS

var translations = map[string]map[string]string{
	"zh":      readTranslations("zh"),
	"zh-Hant": readTranslations("zh-Hant"),
}

func readTranslations(language string) map[string]string {
	data, err := catalogs.ReadFile("translations/" + language + ".json")
	if err != nil {
		panic(err)
	}
	var messages map[string]string
	if err := json.Unmarshal(data, &messages); err != nil {
		panic(err)
	}
	return messages
}

// Only the template is translated. Names, file paths and other values are
// inserted afterwards and never used as translation keys.
func (a *application) tr(source string, args ...any) string {
	if text, ok := translations[a.language][source]; ok {
		source = text
	}
	if len(args) > 0 {
		return fmt.Sprintf(source, args...)
	}
	return source
}

func (a *application) trContext(context, source string) string {
	if text, ok := translations[a.language][context+"|"+source]; ok {
		return text
	}
	return source
}

// The native select works with displayed text. Keep the original values in
// the form, filters and table caches, even across a language change.
func (a *application) selectOption(c *ui.Context, value *string, options []string) ui.Element {
	if translations[a.language] == nil {
		return ui.Select(c, value, options)
	}
	labels := make([]string, len(options))
	for i, option := range options {
		labels[i] = a.tr(option)
	}
	return selectLabel(c, value, options, labels)
}

func selectLabel(c *ui.Context, value *string, options, labels []string) ui.Element {
	selected := labels[max(0, slices.Index(options, *value))]
	control := ui.Select(c, &selected, labels)
	if control.Changed() {
		*value = options[slices.Index(labels, selected)]
	}
	return control
}

func (a *application) languageSettings(c *ui.Context) {
	section(c, a.tr("Language / 语言"), a.tr("Detected on first launch. Save settings to change your language."), func() {
		selectLabel(c, &a.cfg.Language, languages, []string{"English", "简体中文", "繁體中文"}).
			Label(a.tr("Interface language / 界面语言")).Width(240)
	})
}

// History and logs retain their original diagnostics. Translate known errors
// at display time, including a failed operation followed by a separate cause.
func (a *application) errorText(message string) string {
	messages := translations[a.language]
	if message == "" || messages == nil {
		return message
	}
	if text, ok := messages[message]; ok {
		return text
	}
	if action, reason, ok := strings.Cut(message, ": "); ok {
		if format, ok := messages[action+": %s"]; ok {
			return fmt.Sprintf(format, a.tr(reason))
		}
	}
	if reason, code, ok := strings.Cut(message, " ("); ok {
		if text, ok := messages[reason]; ok {
			return text + " (" + code
		}
	}
	if option, ok := strings.CutSuffix(message, " needs a value"); ok {
		return a.tr("%s needs a value", option)
	}
	if option, ok := strings.CutSuffix(message, " is not a supported output option; input and output paths are managed by the app"); ok {
		return a.tr("%s is not a supported output option; input and output paths are managed by the app", option)
	}
	return message
}
