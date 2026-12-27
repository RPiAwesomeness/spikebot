package commands

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

func TestCreateTeamsInvariants(t *testing.T) {
	for _, tc := range []struct {
		name   string
		skills []int
		count  int
		gap    float64
	}{
		{"equal", []int{5, 5, 5, 5, 5, 5}, 3, 0},
		{"uneven", []int{1, 2, 3, 4, 5, 6, 7}, 3, 99},
		{"impossible", []int{0, 10, 20}, 2, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			players := make([]Player, len(tc.skills))
			for i, skill := range tc.skills {
				players[i] = Player{Name: fmt.Sprint(i), Skill: skill}
			}
			teams := createTeams(players, tc.count, tc.gap, time.Millisecond)
			if len(teams.teams) != tc.count {
				t.Fatalf("team count: %d", len(teams.teams))
			}
			seen := make(map[string]bool)
			minSize, maxSize := len(players), 0
			for i, team := range teams.teams {
				n := len(team.players)
				if n < minSize {
					minSize = n
				}
				if n > maxSize {
					maxSize = n
				}
				sum := 0
				for _, p := range team.players {
					if seen[p.Name] {
						t.Fatalf("duplicate: %s", p.Name)
					}
					seen[p.Name] = true
					sum += p.Skill
				}
				if math.Abs(team.skill-float64(sum)/float64(n)) > 1e-9 {
					t.Fatalf("average: %v", team.skill)
				}
				if i > 0 && teams.teams[i-1].skill < team.skill {
					t.Fatal("teams not sorted")
				}
			}
			if len(seen) != len(players) || maxSize-minSize > 1 {
				t.Fatalf("membership or sizes: %v %d %d", seen, minSize, maxSize)
			}
			gap := teams.teams[0].skill - teams.teams[len(teams.teams)-1].skill
			if math.Abs(teams.skillGap-gap) > 1e-9 {
				t.Fatalf("gap: %v want %v", teams.skillGap, gap)
			}
			if tc.name == "equal" && teams.skillGap != 0 {
				t.Fatalf("equal skills gap: %v", teams.skillGap)
			}
			if tc.name == "impossible" && teams.skillGap <= tc.gap {
				t.Fatalf("impossible gap: %v", teams.skillGap)
			}
		})
	}
}

func TestValidateTeamsEligibilityAndCount(t *testing.T) {
	d := isolatedData(t)
	if err := d.SetSignatureRequirement(true); err != nil {
		t.Fatal(err)
	}
	players := []Player{{Name: "Both", Skill: -1}, {Name: "Unsigned", Skill: 4}, {Name: "NoSkill", Skill: -1, Signed: true}}
	err := validateTeams(d, players, 4)
	if err == nil {
		t.Fatal("expected eligibility errors")
	}
	for _, part := range []string{"Players with undefined skill:", "Players without signature:", "Both", "Unsigned", "NoSkill"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("missing %q in %q", part, err)
		}
	}
	if strings.Contains(err.Error(), "not enough") {
		t.Fatalf("eligibility should precede count: %v", err)
	}
	valid := []Player{{Name: "A", Skill: 1, Signed: true}, {Name: "B", Skill: 2, Signed: true}}
	if err := validateTeams(d, valid, 2); err != nil {
		t.Fatal(err)
	}
	if err := validateTeams(d, valid, 3); err == nil || !strings.Contains(err.Error(), "2 players not enough to make 3 teams") {
		t.Fatalf("count error: %v", err)
	}
	if err := d.SetSignatureRequirement(false); err != nil {
		t.Fatal(err)
	}
	if err := validateTeams(d, []Player{{Name: "Unsigned", Skill: 1}}, 1); err != nil {
		t.Fatalf("optional signature: %v", err)
	}
}
