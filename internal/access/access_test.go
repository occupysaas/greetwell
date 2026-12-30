package access

import "testing"

func TestRights(t *testing.T) {
	t.Parallel()
	// What each sees is tested with a database, in internal/server.
	for sees, some := range map[string]bool{All: true, Team: true, Own: true, None: false, "": false, "typo": false} {
		r := Rights{Conversations: sees}
		if (r.NeedConversations() == nil) != some || (r.ConversationsSQL("c", 1) == "false") == some || (r.ConversationsSQL("c", 1) == "true") != (sees == All) {
			t.Errorf("%q sees the wrong conversations", sees)
		}
		for _, p := range Permissions {
			if r.Need(p) == nil {
				t.Errorf("%q allows %s", sees, p)
			}
		}
	}
	for _, p := range Permissions {
		if Everything.Need(p) != nil || refusals[p] == "" {
			t.Errorf("%s is wrong", p)
		}
	}
	for _, r := range []Rights{{}, {Conversations: "x"}, {All, []Permission{"x"}}, {All, []Permission{WriteContacts}}, {None, []Permission{WriteConversations}}} {
		if len(r.Check()) == 0 {
			t.Errorf("%v is accepted", r)
		}
	}
	if wrong := Everything.Check(); len(wrong) > 0 {
		t.Error(wrong)
	}
}
