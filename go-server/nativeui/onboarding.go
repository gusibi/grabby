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
				a.notifyErr("关闭 AI 处理失败: " + err.Error())
				return
			}
			a.aiDraft = nil
			a.reloadView("ai")
			a.reloadView("settings")
			a.notify("已关闭 AI 处理，不会再向模型服务商发送内容")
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
		a.notifyErr("无法保存设置: " + err.Error())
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
					ui.Text(c, onboardingTitles[step]).FontSize(20).FontWeight(700).LetterSpacing(-0.3)
					ui.Text(c, fmt.Sprintf("第 %d 步，共 %d 步", step+1, onboardingSteps)).FontSize(11.5).TextColor(textFaint(c))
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
	"欢迎使用 Grabby",
	"安装 Chrome 扩展",
	"连接浏览器",
	"AI 与隐私",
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
	hint(c, "Grabby 用你已登录的浏览器抓取网页，再把内容归档到本机的 SQLite。它不需要云端账号，内容也不会默认上传到任何服务器。")
	hint(c, "只有你配置 AI 模型后，需要分析的正文才会发送给对应的模型服务商。")
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		quietButton(c, "跳过引导").OnClick(func() { a.finishOnboarding() })
		if primaryButton(c, "开始设置", false).Clicked() {
			a.onboardingStep = 1
		}
	})
}

func (a *App) onboardingExtension(c *ui.Context) {
	hint(c, "采集由 Chrome 扩展完成：它在真实浏览器里打开页面，保留你的登录态。请先安装扩展，并让 Chrome 保持运行。")
	ui.Box(c).Padding(12, 14).Radius(10).Background(bgSubtle(c)).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "扩展会自动连接本机 App，无需复制粘贴地址。").FontSize(12).TextColor(textSoft(c)).Grow(1).MinWidth(0)
			if quietButton(c, "打开 Chrome 应用商店").Clicked() {
				_ = mygo.Shell.OpenExternal(chromeStoreURL)
			}
		})
	})
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		quietButton(c, "上一步").OnClick(func() { a.onboardingStep = 0 })
		if primaryButton(c, "扩展已安装，下一步", false).Clicked() {
			a.onboardingStep = 2
			a.checkBrowserConnection()
		}
	})
}

func (a *App) onboardingConnection(c *ui.Context) {
	hint(c, fmt.Sprintf("扩展会连接 ws://localhost:%d/ws_browser。如果端口被占用，App 会自动顺延并在下方显示实际端口。", a.port()))
	t := c.Theme()
	connected := a.health.BrowserConnected || len(a.browsers) > 0
	color, label := t.Danger, "尚未连接"
	if connected {
		color, label = t.Success, fmt.Sprintf("已连接 %d 个浏览器", len(a.browsers))
		if len(a.browsers) == 0 {
			label = "扩展已连接"
		}
	}
	ui.Box(c).Padding(12, 14).Radius(10).Background(color.Alpha(0.08)).Children(func() {
		ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(7, 7).Radius(4).Background(color)
			ui.Text(c, label).FontSize(12.5).FontWeight(600).TextColor(color).Grow(1).MinWidth(0)
			if quietButton(c, "重新检测").Clicked() {
				a.checkBrowserConnection()
			}
		})
	})
	hint(c, "没连上时依次检查：扩展已启用、Chrome 正在运行、扩展设置里的端口与这里一致。")
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		quietButton(c, "上一步").OnClick(func() { a.onboardingStep = 1 })
		next := "下一步"
		if !connected {
			next = "稍后连接，下一步"
		}
		if primaryButton(c, next, false).Clicked() {
			a.onboardingStep = 3
		}
	})
}

func (a *App) onboardingAI(c *ui.Context) {
	hint(c, "配置 AI 服务商后，Grabby 会把内容的正文发送给该服务商，用于质量评分、摘要、翻译和日报。API Key 只保存在本机数据目录，不会上传到 Grabby 自己的服务器。")
	ui.Box(c).Padding(12, 14).Radius(10).Background(bgSubtle(c)).Children(func() {
		consent := a.aiConsent
		if ui.Checkbox(c, &consent, "我了解并同意将内容发送给我配置的 AI 服务商").Changed() {
			a.setAIConsent(consent)
		}
	})
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		quietButton(c, "上一步").OnClick(func() { a.onboardingStep = 2 })
		if quietButton(c, "稍后配置").Clicked() {
			a.finishOnboarding()
		}
		if primaryButton(c, "去配置模型", false).Clicked() {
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
			ui.Text(c, "启用 AI 功能").FontSize(17).FontWeight(700)
			hint(c, "启用后，AI 分析、日报、翻译与对话会把相关内容的标题、正文或链接发送给你在设置里填写的模型服务商（例如 OpenAI、DeepSeek，或你自建的本地模型）。")
			hint(c, "Grabby 没有自己的服务器，不会把数据发送到其他地方。你可以随时在「设置 → 关于 → 隐私与数据」里关掉。")
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if quietButton(c, "取消").Clicked() {
					a.consentAsk = false
				}
				if primaryButton(c, "同意并启用", false).Clicked() {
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
