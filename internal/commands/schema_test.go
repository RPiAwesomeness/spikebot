package commands

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	dg "github.com/bwmarrin/discordgo"
)

func TestCommandSchemaContract(t *testing.T) {
	expected := map[string][]string{
		"help": nil, "continue": nil, "redo": nil, "update_names": nil,
		"skill set": {"name", "skill"}, "skill increase": {"name", "amount"}, "skill decrease": {"name", "amount"}, "skill show": {"name"}, "skill show_all": nil,
		"skill guest set": {"name", "skill"}, "skill guest increase": {"name", "amount"}, "skill guest decrease": {"name", "amount"}, "skill guest show": {"name"},
		"playing add": nil, "playing remove": nil, "playing clear": nil, "playing show_all": nil, "playing guest add": nil, "playing guest remove": nil,
		"teams": {"count", "max_skill_gap"}, "guest create": {"name", "skill", "signed"}, "guest delete": {"name"}, "guest rename": {"old_name", "new_name"}, "guest sign": nil, "guest unsign": nil, "guest show_all": nil,
		"sign": nil, "unsign": nil, "require_signatures": {"require"},
	}
	actual := map[string][]*dg.ApplicationCommandOption{}
	var walk func(string, []*dg.ApplicationCommandOption)
	walk = func(path string, options []*dg.ApplicationCommandOption) {
		if len(options) > 0 && (options[0].Type == dg.ApplicationCommandOptionSubCommand || options[0].Type == dg.ApplicationCommandOptionSubCommandGroup) {
			for _, option := range options {
				walk(path+" "+option.Name, option.Options)
			}
		} else {
			actual[path] = options
		}
	}
	for _, command := range CommandList {
		if command.DefaultMemberPermissions != nil {
			t.Fatalf("unexpected permission restriction for %s", command.Name)
		}
		walk(command.Name, command.Options)
	}
	if len(actual) != len(expected) {
		t.Fatalf("paths=%d want=%d", len(actual), len(expected))
	}
	bulk := map[string]bool{"playing add": true, "playing remove": true, "playing guest add": true, "playing guest remove": true, "guest sign": true, "guest unsign": true, "sign": true, "unsign": true}
	for path, names := range expected {
		options, ok := actual[path]
		if !ok {
			t.Errorf("missing %s", path)
			continue
		}
		if bulk[path] {
			if len(options) != 24 {
				t.Errorf("%s selectors=%d", path, len(options))
				continue
			}
			for index, option := range options {
				kind := dg.ApplicationCommandOptionUser
				if strings.Contains(path, "guest") {
					kind = dg.ApplicationCommandOptionRole
				}
				if option.Name != fmt.Sprintf("name_%d", index+1) || option.Type != kind || option.Required != (index == 0) {
					t.Errorf("%s selector %d: %+v", path, index, option)
				}
			}
			continue
		}
		var gotNames []string
		for _, option := range options {
			gotNames = append(gotNames, option.Name)
		}
		if !reflect.DeepEqual(gotNames, names) {
			t.Errorf("%s options=%v want=%v", path, gotNames, names)
		}
		for _, option := range options {
			kind := dg.ApplicationCommandOptionUser
			required := true
			switch option.Name {
			case "skill", "amount", "count", "max_skill_gap":
				kind = dg.ApplicationCommandOptionInteger
			case "signed", "require":
				kind = dg.ApplicationCommandOptionBoolean
			case "new_name":
				kind = dg.ApplicationCommandOptionString
			case "old_name":
				kind = dg.ApplicationCommandOptionRole
			case "name":
				if path == "guest create" {
					kind = dg.ApplicationCommandOptionString
				} else if strings.Contains(path, "guest") {
					kind = dg.ApplicationCommandOptionRole
				}
			default:
				t.Errorf("unknown option %s %s", path, option.Name)
			}
			if option.Name == "signed" || option.Name == "max_skill_gap" {
				required = false
			}
			if option.Type != kind || option.Required != required || option.Autocomplete {
				t.Errorf("%s option contract: %+v", path, option)
			}
			minimum, maximum := -1.0, 0.0
			switch option.Name {
			case "skill":
				minimum, maximum = 0, 99
			case "amount":
				minimum, maximum = 1, 99
			case "count":
				minimum = 2
			}
			if minimum >= 0 && (option.MinValue == nil || *option.MinValue != minimum) {
				t.Errorf("%s %s min=%v", path, option.Name, option.MinValue)
			}
			if option.MaxValue != maximum {
				t.Errorf("%s %s max=%v", path, option.Name, option.MaxValue)
			}
			if option.Name == "max_skill_gap" && (option.MinValue != nil || !strings.Contains(option.Description, "defaults to 5")) {
				t.Error("current unbounded gap or description mismatch changed")
			}
		}
	}
	paths := make([]string, 0, len(actual))
	for path := range actual {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	t.Logf("verified %d executable command paths", len(paths))
	if strings.Contains(helpMessage, "continue") || strings.Contains(helpMessage, "redo") {
		t.Fatal("current help omission changed")
	}
	if defaultTeamsMaxSkillGap != 1 {
		t.Fatal("runtime default changed")
	}
}
