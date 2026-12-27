package cloudfile

import "testing"

func TestClassifyWindows(t *testing.T) {
	for _, c := range []struct {
		attrs, state uint32
		want         State
	}{
		{0x20, 0, Local},
		{0x20, cfPlaceholder, Syncing},
		{0x20, cfPlaceholder | cfInSync, Synced},
		{0x20 | AttrRecallOnDataAccess, cfPlaceholder | cfInSync, Online},
		{0x10, cfPlaceholder | cfInSync, None},
	} {
		if got := classifyWindows(c.attrs, c.state); got != c.want {
			t.Errorf("%#x %#x: %q, want %q", c.attrs, c.state, got, c.want)
		}
	}
}
