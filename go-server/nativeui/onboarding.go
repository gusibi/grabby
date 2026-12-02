package nativeui

import (
	"fmt"

	"go-server/internal/config"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// chromeStoreURL is the published extension listing. The listing still
// carries its original name, but the ID is stable across renames.
const chromeStoreURL = "https://chromewebstore.google.com/detail/mcp-%E7%BD%91%E9%A1%B5%E5%86%85%E5%AE%B9%E9%87%87%E9%9B%86%E5%B7%A5%E5%85%B7/hfimnafeekedoeeflppddlkbhcbbnfab"

// feedbackURL opens a pre-filled issue, so a user report carries the version
// and platform without asking them to find it.
const feedbackURL = "https://github.com/gusibi/grabby/issues/new?template=feedback.yml"

const onboardingSteps = 4

// beginOnboarding opens the first-run guide from the top.
func (a *App) beginOnboarding() {
	a.onboardingStep = 0
	a.onboardingOpen = true
}

// finishOnboarding closes the guide and remembers that it was answered, so
// it does not greet every launch. Skipping counts as answering.
func (a *App) finishOnboarding() {
	a.onboardingOpen = false
	a.onboardingDone = true
	a.saveDesktopPrefs(func(cfg *config.DesktopSettings) {
		cfg.OnboardingDone = true
	})
}

// setAIConsent records the user's answer about sending content to the model
// providers they configure. Withdrawing it also turns AI processing off, so
// the switch means what it says instead of only blocking future saves.
func (a *App) setAIConsent(ok bool) {
	a.aiConsent = ok
	a.saveDesktopPrefs(func(cfg *config.DesktopSettings) {
		cfg.AIConsent = ok
	})
	if !ok {
		a.disableAIProcessing()
	}
}

// disableAIProcessing saves the current server-side AI settings with the
// master switch off. It reads the saved settings rather than the draft, so a
// half-edited profile is never written back.
func (a *App) disableAIProcessing() {
	src := a.aiSettings
	if src == nil || !src.Enabled || a.win == nil {
		return
	}
	cp := *src
	cp.Enabled = false
	go func() {
		err := a.client.saveAISettings(cp)
		a.win.Update(func() {
			if err != nil {
				a.notifyErr(tr("Could not turn off AI processing: %s", err.Error()))
				return
			}
			a.aiDraft = nil
			a.reloadView("ai")
			a.reloadView("settings")
			a.notify(tr("AI processing is off. Nothing will be sent to the model provider."))
		})
	}()
}

// saveDesktopPrefs updates the desktop preferences file without dropping the
// fields another panel owns: the API token and external-access switch are
// written by the settings page, the guide and consent flags by this one.
func (a *App) saveDesktopPrefs(mut func(*config.DesktopSettings)) {
	cfg := config.LoadDesktopSettings()
	mut(&cfg)
	if err := config.SaveDesktopSettings(cfg); err != nil {
		a.notifyErr(tr("Could not save settings: %s", err.Error()))
	}
}

// onboardingDialog is the first-run guide. It is a modal rather than a page
// so a new install cannot wander into an empty library before learning that
// the Chrome extension is what fills it.
func (a *App) onboardingDialog(c *ui.Context) {
	if !a.onboardingOpen {
		return
	}
	step := a.onboardingStep
	if step < 0 {
		step = 0
	}
	if step >= onboardingSteps {
		step = onboardingSteps - 1
	}
	a.onboardingStep = step

	ui.Modal(c, &a.onboardingOpen, func() {
		ui.Column(c).Width(520).MaxWidthPercent(92).Gap(18).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				a.brandMark(c)
				ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, tr(onboardingTitles[step])).FontSize(20).FontWeight(700).LetterSpacing(-0.3)
					ui.Text(c, tr("Step %d of %d", step+1, onboardingSteps)).FontSize(11.5).TextColor(textFaint(c))
				})
			})
			stepDots(c, step)
			switch step {
			case 0:
				a.onboardingWelcome(c)
			case 1:
				a.onboardingExtension(c)
			case 2:
				a.onboardingConnection(c)
			default:
				a.onboardingAI(c)
			}
		})
	})
}

var onboardingTitles = [onboardingSteps]string{
	"Welcome to Grabby",
	"Install the Chrome extension",
	"Connect your browser",
	"AI & privacy",
}

// stepDots draws the progress rail: a filled bar for each step reached.
func stepDots(c *ui.Context, step int) {
	t := c.Theme()
	ui.Row(c).Gap(6).Children(func() {
		for i := 0; i < onboardingSteps; i++ {
			color := t.Border
			if i <= step {
				color = t.Accent
			}
			ui.Box(c).Grow(1).Height(3).Radius(2).Background(color)
		}
	})
}

func (a *App) onboardingWelcome(c *ui.Context) {
	hint(c, tr("Grabby captures pages through the browser you're already signed in to, then archives them in a local SQLite database. No cloud account, and nothing is uploaded by default."))
	hint(c, tr("Only after you set up an AI model does an item's text get sent to the provider you chose."))
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		quietButton(c, tr("Skip the guide")).OnClick(func() { a.finishOnboarding() })
		if primaryButton(c, tr("Get started"), false).Clicked() {
			a.onboardingStep = 1
		}
	})
}

func (a *App) onboardingExtension(c *ui.Context) {
	hint(c, tr("Captures run in the Chrome extension, which opens pages in your real, signed-in browser. Install it first and keep Chrome running."))
	ui.Box(c).Padding(12, 14).Radius(10).Background(bgSubtle(c)).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("The extension connects to the app on this computer automatically — no address to copy.")).FontSize(12).TextColor(textSoft(c)).Grow(1).MinWidth(0)
			if quietButton(c, tr("Open the Chrome Web Store")).Clicked() {
				_ = mygo.Shell.OpenExternal(chromeStoreURL)
			}
		})
	})
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		quietButton(c, tr("Back")).OnClick(func() { a.onboardingStep = 0 })
		if primaryButton(c, tr("Extension installed, next"), false).Clicked() {
			a.onboardingStep = 2
			a.checkBrowserConnection()
		}
	})
}

func (a *App) onboardingConnection(c *ui.Context) {
	hint(c, tr("The extension connects to ws://localhost:%d/ws_browser. If that port is taken, the app picks the next free one and shows it below.", a.port()))
	t := c.Theme()
	connected := a.health.BrowserConnected || len(a.browsers) > 0
	color, label := t.Danger, tr("Not connected")
	if connected {
		color, label = t.Success, trn(len(a.browsers), "Connected to %d browser", "Connected to %d browsers")
		label = fmt.Sprintf(label, len(a.browsers))
		if len(a.browsers) == 0 {
			label = tr("Extension connected")
		}
	}
	ui.Box(c).Padding(12, 14).Radius(10).Background(color.Alpha(0.08)).Children(func() {
		ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(7, 7).Radius(4).Background(color)
			ui.Text(c, label).FontSize(12.5).FontWeight(600).TextColor(color).Grow(1).MinWidth(0)
			if quietButton(c, tr("Check again")).Clicked() {
				a.checkBrowserConnection()
			}
		})
	})
	hint(c, tr("If it doesn't connect, check that the extension is enabled, Chrome is running, and the port in the extension settings matches the one shown here."))
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		quietButton(c, tr("Back")).OnClick(func() { a.onboardingStep = 1 })
		next := tr("Continue")
		if !connected {
			next = tr("Skip for now, next")
		}
		if primaryButton(c, next, false).Clicked() {
			a.onboardingStep = 3
		}
	})
}

func (a *App) onboardingAI(c *ui.Context) {
	hint(c, tr("Once you set up an AI provider, Grabby sends item text to it for quality scoring, summaries, translation and digests. Your API key stays in the local data folder and never goes to a Grabby server."))
	ui.Box(c).Padding(12, 14).Radius(10).Background(bgSubtle(c)).Children(func() {
		consent := a.aiConsent
		if ui.Checkbox(c, &consent, tr("I understand and agree to send content to the AI provider I configure")).Changed() {
			a.setAIConsent(consent)
		}
	})
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		quietButton(c, tr("Back")).OnClick(func() { a.onboardingStep = 2 })
		if quietButton(c, tr("Set up later")).Clicked() {
			a.finishOnboarding()
		}
		if primaryButton(c, tr("Set up a model"), false).Clicked() {
			a.finishOnboarding()
			a.settingsTab = "models"
			a.navigate("settings")
		}
	})
}

// consentDialog asks for permission to send content to the user's own model
// provider, shown when they enable AI in settings without having agreed yet.
func (a *App) consentDialog(c *ui.Context) {
	if !a.consentAsk {
		return
	}
	ui.Modal(c, &a.consentAsk, func() {
		ui.Column(c).Width(460).MaxWidthPercent(92).Gap(14).Children(func() {
			ui.Text(c, tr("Turn on AI")).FontSize(17).FontWeight(700)
			hint(c, tr("With AI on, analysis, digests, translation and chat send the relevant titles, text or links to the model provider you configured — OpenAI, DeepSeek, or a local model you run."))
			hint(c, tr("Grabby has no servers of its own and sends your data nowhere else. You can turn this off any time under Settings → About → Privacy & data."))
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if quietButton(c, tr("Cancel")).Clicked() {
					a.consentAsk = false
				}
				if primaryButton(c, tr("Agree and turn on"), false).Clicked() {
					a.consentAsk = false
					a.setAIConsent(true)
					a.saveAIDraft()
				}
			})
		})
	})
}

// checkBrowserConnection refreshes the health and browser list, so the
// onboarding status catches up after the user enables the extension.
func (a *App) checkBrowserConnection() {
	if a.win == nil {
		return
	}
	go func() {
		h, err := a.client.health()
		if err != nil {
			return
		}
		b, berr := a.client.browsers()
		a.win.Update(func() {
			a.health = h
			if berr == nil {
				a.browsers = b.Browsers
			}
		})
	}()
}
