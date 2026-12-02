package accounts

import "strings"

// maxUserAgentLength caps how much of the User-Agent header is looked at.
const maxUserAgentLength = 512

// DescribeDevice reduces a User-Agent header to a coarse "browser/system" label such as
// "chrome/windows" for the session list. The header itself is never stored: it is detailed enough
// to tell users apart, and the label is all the list needs. The frontend translates the parts.
func DescribeDevice(userAgent string) string {
	if len(userAgent) > maxUserAgentLength {
		userAgent = userAgent[:maxUserAgentLength]
	}
	return browserOf(userAgent) + "/" + systemOf(userAgent)
}

func browserOf(userAgent string) string {
	// Order matters: Edge also says "Chrome", Chrome also says "Safari".
	switch {
	case strings.Contains(userAgent, "Edg/"), strings.Contains(userAgent, "EdgA/"), strings.Contains(userAgent, "EdgiOS/"):
		return "edge"
	case strings.Contains(userAgent, "Firefox/"), strings.Contains(userAgent, "FxiOS/"):
		return "firefox"
	case strings.Contains(userAgent, "Chrome/"), strings.Contains(userAgent, "CriOS/"):
		return "chrome"
	case strings.Contains(userAgent, "Safari/"):
		return "safari"
	default:
		return "other"
	}
}

func systemOf(userAgent string) string {
	// Order matters: Android also says "Linux", iPhones also say "Mac OS X".
	switch {
	case strings.Contains(userAgent, "Android"):
		return "android"
	case strings.Contains(userAgent, "iPhone"), strings.Contains(userAgent, "iPad"):
		return "ios"
	case strings.Contains(userAgent, "Windows"):
		return "windows"
	case strings.Contains(userAgent, "Mac OS X"), strings.Contains(userAgent, "Macintosh"):
		return "macos"
	case strings.Contains(userAgent, "Linux"):
		return "linux"
	default:
		return "other"
	}
}
