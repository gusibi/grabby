package nativeui

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"go-server/internal/config"

	"github.com/egoist/mygo"
)

// Language is the interface language the user chose. "auto" follows the
// system languages; a concrete tag overrides them.
type Language string

const (
	LanguageAuto Language = "auto"
	LanguageZH   Language = "zh"
	LanguageEN   Language = "en"
)

// uiLang holds the language of the frame being built. Native UI rendering
// happens on the UI thread, but background goroutines format error messages
// too, so the value is stored atomically and read through uiLanguage.
var uiLang atomic.Value // Language

func uiLanguage() Language {
	if lang, ok := uiLang.Load().(Language); ok && lang != "" {
		return lang
	}
	return LanguageEN
}

func setUILanguage(lang Language) {
	uiLang.Store(lang)
}

func normalizeLanguage(pref string) Language {
	switch Language(strings.ToLower(strings.TrimSpace(pref))) {
	case LanguageZH:
		return LanguageZH
	case LanguageEN:
		return LanguageEN
	default:
		return LanguageAuto
	}
}

// resolveLanguage turns a preference into a concrete language, following the
// system when the preference is auto.
func resolveLanguage(pref Language) Language {
	switch pref {
	case LanguageZH, LanguageEN:
		return pref
	}
	for _, tag := range mygo.App.PreferredLanguages() {
		tag = strings.ToLower(tag)
		if strings.HasPrefix(tag, "zh") {
			return LanguageZH
		}
		if strings.HasPrefix(tag, "en") {
			return LanguageEN
		}
	}
	if strings.HasPrefix(strings.ToLower(os.Getenv("LANG")), "zh") {
		return LanguageZH
	}
	return LanguageEN
}

// applyLanguage resolves the preference into uiLang for the frame about to be
// built.
func (a *App) applyLanguage() {
	setUILanguage(resolveLanguage(a.langPref))
}

// tr returns the interface text for msg in the current language. The English
// text is the message key, so an untranslated string degrades to English
// rather than to another language; the Chinese catalog lives in i18n_zh.go.
func tr(msg string, args ...any) string {
	if uiLanguage() == LanguageZH {
		if translated, ok := zhMessages[msg]; ok {
			msg = translated
		}
	}
	if len(args) == 0 {
		return msg
	}
	return fmt.Sprintf(msg, args...)
}

// trn picks a plural form. Chinese has no plural, so both forms resolve to the
// entry keyed by other.
func trn(n int, one, other string) string {
	if uiLanguage() != LanguageZH && n == 1 {
		return tr(one)
	}
	return tr(other)
}

// categoryLabel translates the built-in category names seeded by the server.
// Categories the user created are shown as written.
func categoryDisplay(name string) string {
	if uiLanguage() == LanguageZH {
		return name
	}
	if translated, ok := categoryNames[name]; ok {
		return translated
	}
	return name
}

var categoryNames = map[string]string{
	"科技": "Tech",
	"新闻": "News",
	"播客": "Podcast",
	"阅读": "Reading",
	"商业": "Business",
	"产品": "Product",
	"设计": "Design",
	"财经": "Finance",
	"生活": "Life",
	"健康": "Health",
	"科学": "Science",
	"文化": "Culture",
	"教育": "Education",
	"娱乐": "Entertainment",
	"体育": "Sports",
}

// dateLong formats a calendar date the way each language reads it.
func dateLong(t time.Time) string {
	if uiLanguage() == LanguageZH {
		return t.Format("2006 年 1 月 2 日")
	}
	return t.Format("January 2, 2006")
}

// readerHTMLLang is the lang attribute of the embedded reading document.
func readerHTMLLang() string {
	if uiLanguage() == LanguageZH {
		return "zh-CN"
	}
	return "en"
}

// changeLanguage stores the preference, applies it at once and lets MyGo's own
// menus and controls follow. "auto" hands control back to the system.
func (a *App) changeLanguage(pref Language) {
	a.langPref = pref
	a.saveDesktopPrefs(func(cfg *config.DesktopSettings) {
		cfg.Language = string(pref)
	})
	if pref == LanguageAuto {
		mygo.App.SetLocale("")
	} else {
		mygo.App.SetLocale(string(pref))
	}
	a.applyLanguage()
}

// displayVersionText localizes the version label of a source build. Release
// versions are numbers and pass through unchanged.
func displayVersionText(v string) string {
	if v == "dev" {
		return tr("Dev build")
	}
	return v
}

// TrayLabels returns the desktop shell's menu texts for pref, so the tray menu
// can be built before any window frame has resolved a language.
func TrayLabels(pref, version, apiAddr string) (open, versionLabel, tooltip, quit string) {
	old := uiLanguage()
	setUILanguage(resolveLanguage(normalizeLanguage(pref)))
	defer setUILanguage(old)
	return tr("Open %s", "Grabby"),
		tr("Version %s", displayVersionText(version)),
		tr("Grabby · API %s", apiAddr),
		tr("Quit %s", "Grabby")
}
