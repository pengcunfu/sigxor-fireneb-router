package cli

import (
	"slices"
	"testing"
)

func TestParseArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		cfg  string
		cmd  string
		rest []string
	}{
		{name: "默认 run", args: nil, cmd: "run"},
		{name: "配置在命令前", args: []string{"-c", "a.json", "stats", "--json"}, cfg: "a.json", cmd: "stats", rest: []string{"--json"}},
		{name: "配置在命令后", args: []string{"serve", "-c", "a.json"}, cfg: "a.json", cmd: "serve"},
		{name: "长参数等号", args: []string{"--config=b.json", "web", "-addr", ":1"}, cfg: "b.json", cmd: "web", rest: []string{"-addr", ":1"}},
		{name: "分隔符后全部为位置参数", args: []string{"--config=x.json", "--", "config", "claude"}, cfg: "x.json", cmd: "config", rest: []string{"claude"}},
		{name: "短参数等号", args: []string{"-c=c.json", "version"}, cfg: "c.json", cmd: "version"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, cmd, rest, err := parseArgs(tt.args)
			if err != nil {
				t.Fatalf("parseArgs(%v) 错误: %v", tt.args, err)
			}
			if cfg != tt.cfg || cmd != tt.cmd || !slices.Equal(rest, tt.rest) {
				t.Errorf("parseArgs(%v) = (%q, %q, %v), want (%q, %q, %v)",
					tt.args, cfg, cmd, rest, tt.cfg, tt.cmd, tt.rest)
			}
		})
	}
}

func TestParseArgsMissingValue(t *testing.T) {
	if _, _, _, err := parseArgs([]string{"-c"}); err == nil {
		t.Error("缺少配置路径时应返回错误")
	}
}
