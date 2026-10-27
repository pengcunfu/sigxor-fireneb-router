package main

import (
	"fmt"
	"strconv"
	"strings"
)

// flagSpec 描述一个可识别的命令行开关。
type flagSpec struct {
	name   string
	hasArg bool
}

// parseFlags 从 args 里抽出已知开关，其余按顺序作为位置参数返回。
//
// 支持 --name value、--name=value 两种写法，单双连字符都可以。
// 未知开关直接报错，避免用户以为选项生效了。
func parseFlags(args []string, specs ...flagSpec) (map[string]string, []string, error) {
	known := make(map[string]flagSpec, len(specs))
	for _, s := range specs {
		known[s.name] = s
	}

	values := map[string]string{}
	var positional []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			positional = append(positional, a)
			continue
		}

		name := strings.TrimLeft(a, "-")
		inline := ""
		hasInline := false
		if idx := strings.Index(name, "="); idx >= 0 {
			inline = name[idx+1:]
			name = name[:idx]
			hasInline = true
		}
		// 负数之类的值不是开关
		if _, err := strconv.Atoi(name); err == nil {
			positional = append(positional, a)
			continue
		}

		spec, ok := known[name]
		if !ok {
			return nil, nil, fmt.Errorf("未知参数: %s", a)
		}
		if !spec.hasArg {
			if hasInline {
				return nil, nil, fmt.Errorf("%s 不接受参数", a)
			}
			values[name] = "true"
			continue
		}
		if hasInline {
			values[name] = inline
			continue
		}
		if i+1 >= len(args) {
			return nil, nil, fmt.Errorf("%s 需要一个参数", a)
		}
		i++
		values[name] = args[i]
	}

	return values, positional, nil
}

// noArgs 校验不接受额外参数的命令。
func noArgs(cmd string, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("命令 %s 不接受参数: %s", cmd, strings.Join(args, " "))
	}
	return nil
}
