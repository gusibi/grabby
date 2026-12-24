package nativeui

import (
	"fmt"

	"go-server/internal/config"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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
	a.onboardingStepShown = -1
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
		a.post(func() {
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
	_, err := config.UpdateDesktopSettings(func(cfg *config.DesktopSettings) error {
		mut(cfg)
		return nil
	})
	if err != nil {
		a.notifyErr(tr("Could not save settings: %s", err.Error()))
	}
}

// onboardingDialog is the first-run guide. It is a modal rather than a page
// so a new install cannot wander into an empty library before learning that
// the Chrome extension is what fills it.
func (a *App) onboardingDialog() {
	step := a.onboardingStep
	if step < 0 {
		step = 0
	}
	if step >= onboardingSteps {
		step = onboardingSteps - 1
	}
	a.onboardingStep = step

	dir := float32(0)
	if a.onboardingOpen {
		if a.onboardingStepShown >= 0 && a.onboardingStepShown != step {
			if step > a.onboardingStepShown {
				dir = 14
			} else {
				dir = -14
			}
		}
		a.onboardingStepShown = step
	}

	a.modal(&a.onboardingOpen, func() {
		ui.Column().Style(s.Width(520), s.MaxWidth(s.Percent(92)), s.Gap(18)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				a.brandMark()
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text(tr(onboardingTitles[step])).Style(s.FontSize(20), s.FontWeight(700), s.LetterSpacing(-0.3))
					ui.Text(tr("Step %d of %d", step+1, onboardingSteps)).Style(s.FontSize(11.5), s.TextColor(textFaint()))
				})
			})
			stepDots(step)
			body := ui.Column().Style(s.Gap(18))
			if dir != 0 {
				// Steps are a linear flow: the incoming step enters from the
				// side the user moved toward, so forward and back feel distinct.
				body.Style(
					ui.Animate(pageTransition()),
					s.Enter(s.Opacity(0), s.Translate(dir, 0)),
				)
			}
			body.Children(func() {
				switch step {
				case 0:
					a.onboardingWelcome()
				case 1:
					a.onboardingExtension()
				case 2:
					a.onboardingConnection()
				default:
					a.onboardingAI()
				}
			})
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
func stepDots(step int) {
	ui.Row().Style(s.Gap(6)).Children(func() {
		for i := 0; i < onboardingSteps; i++ {
			color := s.Palette.Border
			if i <= step {
				color = s.Palette.Accent
			}
			ui.Box().Style(s.Grow(1), s.Height(3), s.Radius(2), s.Background(color), ui.Animate(microTransition()))
		}
	})
}

func (a *App) onboardingWelcome() {
	hint(tr("Grabby captures pages through the browser you're already signed in to, then archives them in a local SQLite database. No cloud account, and nothing is uploaded by default."))
	hint(tr("Only after you set up an AI model does an item's text get sent to the provider you chose."))
	ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
		quietButton(tr("Skip the guide")).OnClick(a.action(func() { a.finishOnboarding() }))
		primaryButton(tr("Get started"), false).OnClick(a.action(func() {
			a.onboardingStep = 1
		}))
	})
}

func (a *App) onboardingExtension() {
	hint(tr("Captures run in the Chrome extension, which opens pages in your real, signed-in browser. Install it first and keep Chrome running."))
	ui.Box().Style(s.Padding(12, 14), s.Radius(10), s.Background(bgSubtle())).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(tr("The extension connects to the app on this computer automatically — no address to copy.")).Style(s.FontSize(12), s.TextColor(textSoft()), s.Grow(1), s.MinWidth(0))
			quietButton(tr("Open the Chrome Web Store")).OnClick(a.action(func() {
				_ = mygo.Shell.OpenExternal(chromeStoreURL)
			}))
		})
	})
	ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
		quietButton(tr("Back")).OnClick(a.action(func() { a.onboardingStep = 0 }))
		primaryButton(tr("Extension installed, next"), false).OnClick(a.action(func() {
			a.onboardingStep = 2
			a.checkBrowserConnection()
		}))
	})
}

func (a *App) onboardingConnection() {
	hint(tr("The extension connects to ws://localhost:%d/ws_browser. If that port is taken, the app picks the next free one and shows it below.", a.port()))

	online := a.onlineBrowserCount()
	connected := a.browserConnected()
	color, label := s.Palette.Danger, tr("Not connected")
	if connected {
		color, label = s.Palette.Success, trn(online, "Connected to %d browser", "Connected to %d browsers")
		label = fmt.Sprintf(label, online)
		if online == 0 {
			label = tr("Extension connected")
		}
	}
	ui.Box().Style(s.Padding(12, 14), s.Radius(10), s.Background(color.Alpha(0.08))).Children(func() {
		ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(color))
			ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(color), s.Grow(1), s.MinWidth(0))
			quietButton(tr("Check again")).OnClick(a.action(func() {
				a.checkBrowserConnection()
			}))
		})
	})
	hint(tr("If it doesn't connect, check that the extension is enabled, Chrome is running, and the port in the extension settings matches the one shown here."))
	ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
		quietButton(tr("Back")).OnClick(a.action(func() { a.onboardingStep = 1 }))
		next := tr("Continue")
		if !connected {
			next = tr("Skip for now, next")
		}
		primaryButton(next, false).OnClick(a.action(func() {
			a.onboardingStep = 3
		}))
	})
}

func (a *App) onboardingAI() {
	hint(tr("Once you set up an AI provider, Grabby sends item text to it for quality scoring, summaries, translation and digests. Your API key stays in the local data folder and never goes to a Grabby server."))
	ui.Box().Style(s.Padding(12, 14), s.Radius(10), s.Background(bgSubtle())).Children(func() {
		consent := a.aiConsent
		checkboxInput(&consent, tr("I understand and agree to send content to the AI provider I configure")).OnChange(a.action(func() {
			a.setAIConsent(consent)
		}))
	})
	ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
		quietButton(tr("Back")).OnClick(a.action(func() { a.onboardingStep = 2 }))
		quietButton(tr("Set up later")).OnClick(a.action(func() {
			a.finishOnboarding()
		}))
		primaryButton(tr("Set up a model"), false).OnClick(a.action(func() {
			a.finishOnboarding()
			a.settingsTab = "models"
			a.navigate("settings")
		}))
	})
}

// consentDialog asks for permission to send content to the user's own model
// provider, shown when they enable AI in settings without having agreed yet.
func (a *App) consentDialog() {
	a.modal(&a.consentAsk, func() {
		ui.Column().Style(s.Width(460), s.MaxWidth(s.Percent(92)), s.Gap(14)).Children(func() {
			ui.Text(tr("Turn on AI")).Style(s.FontSize(17), s.FontWeight(700))
			hint(tr("With AI on, analysis, digests, translation and chat send the relevant titles, text or links to the model provider you configured — OpenAI, DeepSeek, or a local model you run."))
			hint(tr("Grabby has no servers of its own and sends your data nowhere else. You can turn this off any time under Settings → About → Privacy & data."))
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				quietButton(tr("Cancel")).OnClick(a.action(func() {
					a.consentAsk = false
				}))
				primaryButton(tr("Agree and turn on"), false).OnClick(a.action(func() {
					a.consentAsk = false
					a.setAIConsent(true)
					a.saveAIDraft()
				}))
			})
		})
	})
}

func (a *App) checkBrowserConnection() {
	a.browserRefresh.invalidate()
	if a.win != nil {
		a.invalidateView()
	}
}
