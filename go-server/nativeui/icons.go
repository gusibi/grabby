package nativeui

import "github.com/egoist/mygo/ui"

func mustIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
}

func mustFillIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="currentColor">` + paths + `</svg>`))
}

const thumbOutline = `<path d="M6.5 8.25v9.25h-4v-9.25zM6.5 9l3.1-4.75V2.5h1.1a1.8 1.8 0 0 1 1.8 1.8v3.2h3.2a1.7 1.7 0 0 1 1.65 2.1l-1.45 6.45a1.85 1.85 0 0 1-1.8 1.45h-4.55a3.1 3.1 0 0 1-1.6-.45l-1.45-.9"/>`

var (
	iconToday     = mustIcon(`<rect x="2.5" y="3.5" width="15" height="13" rx="2.5"/><path d="M2.5 8h15M6.5 2.5v2M13.5 2.5v2"/>`)
	iconLibrary   = mustIcon(`<rect x="2.5" y="3" width="6" height="14" rx="1.5"/><rect x="10.5" y="3" width="7" height="6" rx="1.5"/><rect x="10.5" y="11" width="7" height="6" rx="1.5"/>`)
	iconRSS       = mustIcon(`<circle cx="5" cy="15" r="1.4"/><path d="M3.5 3.5v5a8 8 0 0 0 8 8h2M3.5 3.5a13 13 0 0 1 13 13"/>`)
	iconNews      = mustIcon(`<rect x="2.5" y="4" width="15" height="12.5" rx="2"/><path d="M5 7.5h5v4H5zM12 7.5h3M12 10h3M5 13.5h10"/>`)
	iconAI        = mustFillIcon(`<path d="M10 2.2l1.5 4.1 4.3.3-3.3 2.7 1.1 4.2L10 11.2l-3.6 2.3 1.1-4.2L4.2 6.6l4.3-.3z"/>`)
	iconDaily     = mustIcon(`<rect x="3" y="2.5" width="14" height="15" rx="2"/><path d="M6.5 6.5h7M6.5 9.5h7M6.5 12.5h4"/>`)
	iconDevices   = mustIcon(`<rect x="2" y="3.5" width="16" height="11" rx="2"/><path d="M7 17h6M10 14.5V17"/>`)
	iconAPI       = mustIcon(`<path d="M7 5 3 10l4 5M13 5l4 5-4 5M11.5 3.5l-3 13"/>`)
	iconSettings  = mustIcon(`<g transform="scale(0.8333)" stroke-width="1.8"><path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/></g>`)
	iconWorkspace = mustIcon(`<path d="M10.5 3.5H5a2 2 0 0 0-2 2v9.5a2 2 0 0 0 2 2h9.5a2 2 0 0 0 2-2V9.5"/><path d="M15.2 2.8a1.75 1.75 0 0 1 2.48 2.48L10.5 12.5 7.5 13.25l.75-3z"/>`)
	iconSearch    = mustIcon(`<circle cx="8.5" cy="8.5" r="5"/><path d="M12.2 12.2 17 17"/>`)
	iconStar      = mustFillIcon(`<path d="M10 2.5l2.3 4.7 5.2.8-3.8 3.7.9 5.2L10 14.4l-4.6 2.5.9-5.2L2.5 8l5.2-.8z"/>`)
	iconStarLine  = mustIcon(`<path d="M10 2.8l2.2 4.5 5 .7-3.6 3.5.8 5L10 14.2l-4.4 2.3.8-5L2.8 8l5-.7z"/>`)
	iconExternal  = mustIcon(`<path d="M8 4H4.5A1.5 1.5 0 0 0 3 5.5v10A1.5 1.5 0 0 0 4.5 17h10a1.5 1.5 0 0 0 1.5-1.5V12"/><path d="M11.5 3H17v5.5M17 3l-7 7"/>`)
	iconClose     = mustIcon(`<path d="M5 5l10 10M15 5 5 15"/>`)
	iconPlus      = mustIcon(`<path d="M10 4v12M4 10h12"/>`)
	iconRefresh   = mustIcon(`<path d="M16.2 10a6.2 6.2 0 1 1-1.9-4.5"/><path d="M16.5 3v4.2h-4.2"/>`)
	iconChevronL  = mustIcon(`<path d="M12.5 4.5 7 10l5.5 5.5"/>`)
	iconFolder    = mustIcon(`<path d="M2.5 6a2 2 0 0 1 2-2h4l2 2h5a2 2 0 0 1 2 2v6a2 2 0 0 1-2 2h-11a2 2 0 0 1-2-2z"/>`)
	iconChevronD  = mustIcon(`<path d="M4.5 7.5 10 13l5.5-5.5"/>`)
	iconThumbUp   = mustIcon(thumbOutline)
	iconThumbDown = mustIcon(`<g transform="rotate(180 10 10)">` + thumbOutline + `</g>`)
	iconReadLater = mustIcon(`<path d="M6 3h8a1.5 1.5 0 0 1 1.5 1.5V17L10 13.5 4.5 17V4.5A1.5 1.5 0 0 1 6 3z"/>`)
	iconChevronR  = mustIcon(`<path d="M7.5 4.5 13 10l-5.5 5.5"/>`)
	iconGrid      = mustIcon(`<rect x="3" y="3" width="6" height="6" rx="1"/><rect x="11" y="3" width="6" height="6" rx="1"/><rect x="3" y="11" width="6" height="6" rx="1"/><rect x="11" y="11" width="6" height="6" rx="1"/>`)
	iconList      = mustIcon(`<path d="M3.5 5h13M3.5 10h13M3.5 15h13"/>`)
	iconCheck     = mustIcon(`<path d="M4 10.5 8 14.5 16 5.5"/>`)
	iconInbox     = mustIcon(`<path d="M3 11.5V6a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v5.5"/><path d="M3 11.5h4l1.2 2h3.6l1.2-2h4V15a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)
	iconPlay      = mustFillIcon(`<path d="M6.5 4.2v11.6L16 10z"/>`)
	iconPause     = mustFillIcon(`<rect x="5.5" y="4" width="3.2" height="12" rx="1"/><rect x="11.3" y="4" width="3.2" height="12" rx="1"/>`)
	iconTrash     = mustIcon(`<path d="M3.5 5.5h13M8 3h4M5.5 5.5l.7 10a1.5 1.5 0 0 0 1.5 1.4h4.6a1.5 1.5 0 0 0 1.5-1.4l.7-10"/>`)
	iconEdit      = mustIcon(`<path d="M13.5 3.5l3 3L7 16H4v-3z"/>`)
	iconBolt      = mustFillIcon(`<path d="M11 2 4 11h5l-1 7 7-9h-5z"/>`)
	iconCopy      = mustIcon(`<rect x="6.5" y="6.5" width="10" height="10" rx="2"/><path d="M13.5 6.5v-2a2 2 0 0 0-2-2h-7a2 2 0 0 0-2 2v7a2 2 0 0 0 2 2h2"/>`)
	iconTranslate = mustIcon(`<path d="M3 5h8M7 3v2c0 3.2-1.7 6-4 8M4.5 9c1.1 2 2.9 3.5 5 4.5"/><path d="M11 17l3-8 3 8M12.2 14.5h3.6"/>`)
	iconSparkle   = mustFillIcon(`<path d="M10 2.4l1.35 3.75L15.1 7.5l-3.75 1.35L10 12.6 8.65 8.85 4.9 7.5l3.75-1.35zM15.4 12l.8 2.2 2.2.8-2.2.8-.8 2.2-.8-2.2-2.2-.8 2.2-.8zM4.6 12.6l.6 1.65 1.65.6-1.65.6-.6 1.65-.6-1.65-1.65-.6 1.65-.6z"/>`)
)
