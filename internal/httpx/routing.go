package httpx

import (
	"strconv"
	"strings"
)

// IsAdminPage identifies administrative documents; authorization remains in Handler.
func IsAdminPage(path string) bool {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return false
	}
	// The ingestion health document shares the protected administration dispatcher.
	// ISSUE-294: the logs document does too; its download is a query on the same path.
	if SettingsTab(path) != "" || path == "/admin/health" || path == "/admin/logs" || path == "/admin" || IsAccountPath(path) || path == "/admin/settings" || path == "/admin/redeem" || path == "/admin/sign-out" || path == LoginDestination {
		return true
	}
	p := strings.Split(strings.Trim(path, "/"), "/")
	if IsReconciliationContextPath(path) {
		return true
	}
	if len(p) == 4 && p[0] == "admin" && p[1] == "profile" && (p[3] == "export" || p[3] == "delete-review") {
		return true
	}
	if (len(p) == 4 || len(p) == 5 && (p[4] == "review" || MediaTaskAllowed(p[2], p[4]))) && slugPattern.MatchString(p[0]) && p[1] == "manage" && (p[2] == "artist" || p[2] == "album" || p[2] == "track") {
		switch p[0] {
		case "apis", "image", "assets", "public", "web-assets", "preview-assets", "admin", "account", "login", "theme-helper", "artist", "album", "track", "chart", "listens", "rewind":
			return false
		}
		return true
	}
	return false
}

// IsReconciliationContextPath recognizes the account tab of an administrator-operated profile.
func IsReconciliationContextPath(path string) bool {
	p := strings.Split(strings.Trim(path, "/"), "/")
	if len(p) != 4 || p[0] != "admin" || p[1] != "profile" || p[3] != "reconciliation" {
		return false
	}
	n, err := strconv.ParseInt(p[2], 10, 32)
	return err == nil && n > 0
}
