package supervisor

import "ohmytai/desktop/internal/lang"

// The words of the names this package makes up for apps. They are shown and
// never kept.
var (
	// unnamed is followed by a few letters of the identity.
	unnamed = lang.T("未命名应用", "Unnamed app")
	// oldSuffix follows the name of an old app that a current one has too. It
	// is made of characters a name may have, or the page refuses it.
	oldSuffix = lang.T(" 历史", " - old")
)
