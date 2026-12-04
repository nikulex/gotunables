package httptargeting

import (
	"strings"

	useragent "github.com/mileusna/useragent"
	tunables "github.com/nikulex/gotunables"
)

func init() {
	for _, name := range []string{"countries", "languages", "regions", "cities"} {
		tunables.RegisterSource(name, tunables.StaticSource[string](nil))
	}
	tunables.RegisterSource("browsers", Browsers())
	tunables.RegisterSource("systems", Systems())
	tunables.RegisterSource("devices", Devices())
}

// Browsers is the list of the browsers the User-Agent parser knows.
func Browsers() tunables.DataSource[string] {
	return tunables.StaticSource(namedList(
		useragent.Chrome, useragent.Firefox, useragent.Safari, useragent.Edge, useragent.Opera, useragent.OperaMini, useragent.OperaTouch,
		useragent.Vivaldi, useragent.SamsungBrowser, useragent.InternetExplorer, useragent.HeadlessChrome,
		useragent.FacebookApp, useragent.InstagramApp, useragent.TiktokApp))
}

// Systems is the list of the operating systems the User-Agent parser knows.
func Systems() tunables.DataSource[string] {
	return tunables.StaticSource(namedList(
		useragent.Windows, useragent.WindowsPhone, useragent.MacOS, useragent.IOS, useragent.Android, useragent.Linux,
		useragent.ChromeOS, useragent.FreeBSD, useragent.BlackBerry, useragent.Harmony))
}

// Devices is the list of the kinds of device: mobile, tablet, desktop, bot.
func Devices() tunables.DataSource[string] {
	return tunables.StaticSource(namedList("Mobile", "Tablet", "Desktop", "Bot"))
}

func namedList(names ...string) []tunables.Item[string] {
	out := make([]tunables.Item[string], len(names))
	for i, n := range names {
		out[i] = tunables.Item[string]{ID: strings.ToLower(n), Name: n}
	}
	return out
}
