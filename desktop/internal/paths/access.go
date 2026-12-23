package paths

// The ACL predicate is independent of the Win32 calls so both success
// and fail-closed cases can be exercised with synthetic metadata.
type grant struct {
	sid   string
	mask  uint32
	flags uint8
}

const (
	systemSID   = "S-1-5-18"
	fullControl = 0x1f01ff // FILE_ALL_ACCESS
	inheritBoth = 0x03     // OBJECT_INHERIT_ACE | CONTAINER_INHERIT_ACE
	inherited   = 0x10     // INHERITED_ACE
)

func privateACL(user, owner string, dir, root, protected bool, acl []grant) bool {
	if user == "" || user == systemSID || owner != user || (root && !protected) || len(acl) != 2 {
		return false
	}
	var hasUser, hasSystem bool
	for _, a := range acl {
		want := uint8(0)
		if dir {
			want = inheritBoth
		}
		// Children may inherit from the already pinned private root. No
		// inherit-only, partial, extra or non-propagating grant is accepted.
		if a.mask != fullControl || a.flags&^inherited != want || (root && a.flags&inherited != 0) {
			return false
		}
		switch a.sid {
		case user:
			hasUser = true
		case systemSID:
			hasSystem = true
		default:
			return false
		}
	}
	return hasUser && hasSystem
}
