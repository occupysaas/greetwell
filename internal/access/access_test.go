package access

import "testing"

func TestRights(t *testing.T) {
	t.Parallel()
	me, other := int64(1), int64(2)
	for _, c := range []struct {
		sees            string
		mine, his, free bool
		sql             string
	}{
		{All, true, true, true, "true"},
		{Own, true, false, true, "(c.assignee IS NULL OR c.assignee = 1)"},
		{None, false, false, false, "false"},
		{"", false, false, false, "false"},
		{"typo", false, false, false, "false"},
	} {
		r := Rights{Conversations: c.sees}
		if r.SeesConversation(me, &me) != c.mine || r.SeesConversation(me, &other) != c.his || r.SeesConversation(me, nil) != c.free || r.ConversationsSQL("c", me) != c.sql {
			t.Errorf("%q sees the wrong conversations", c.sees)
		}
		if (r.NeedConversations() == nil) != c.free {
			t.Errorf("%q: NeedConversations is wrong", c.sees)
		}
		for _, p := range Permissions {
			if r.Need(p) == nil {
				t.Errorf("%q allows %s", c.sees, p)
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
