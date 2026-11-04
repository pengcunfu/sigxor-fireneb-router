package tray

import "testing"

func TestDashboardURL(t *testing.T) {
	cases := []struct {
		listen, prefix, want string
	}{
		{"127.0.0.1:4169", "/dashboard/", "http://127.0.0.1:4169/dashboard/"},
		{":4169", "/dashboard/", "http://127.0.0.1:4169/dashboard/"},
		{"0.0.0.0:4169", "/dashboard/", "http://127.0.0.1:4169/dashboard/"},
		{"[::]:4169", "dashboard/", "http://127.0.0.1:4169/dashboard/"},
		{"", "/dashboard/", "http://127.0.0.1:4169/dashboard/"},
	}
	for _, c := range cases {
		if got := DashboardURL(c.listen, c.prefix); got != c.want {
			t.Errorf("DashboardURL(%q, %q) = %q, want %q", c.listen, c.prefix, got, c.want)
		}
	}
}
