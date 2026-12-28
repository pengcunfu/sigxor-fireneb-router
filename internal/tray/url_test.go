package tray

import "testing"

func TestBaseURL(t *testing.T) {
	cases := []struct {
		listen, want string
	}{
		{"127.0.0.1:4169", "http://127.0.0.1:4169"},
		{"0.0.0.0:4169", "http://127.0.0.1:4169"},
		{"localhost:4179", "http://localhost:4179"},
	}
	for _, c := range cases {
		if got := BaseURL(c.listen); got != c.want {
			t.Errorf("BaseURL(%q) = %q, want %q", c.listen, got, c.want)
		}
	}
}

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
