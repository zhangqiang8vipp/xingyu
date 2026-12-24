package mcp

import (
	"reflect"
	"testing"
)

func TestResolveRoomRecipients(t *testing.T) {
	cases := []struct {
		name      string
		toAgent   string
		toAgents  []string
		broadcast bool
		wantStr   string
		wantList  []string
	}{
		{
			name:     "single legacy to_agent",
			toAgent:  "@codex",
			wantStr:  "codex",
			wantList: []string{"codex"},
		},
		{
			name:     "multi recipients array",
			toAgents: []string{"doubao-app", "agy-app"},
			wantStr:  "doubao-app,agy-app",
			wantList: []string{"doubao-app", "agy-app"},
		},
		{
			name:     "legacy plus array merged and deduped",
			toAgent:  "@agy-app",
			toAgents: []string{"doubao-app", "AGY-APP", "  ", "@doubao-app"},
			wantStr:  "agy-app,doubao-app",
			wantList: []string{"agy-app", "doubao-app"},
		},
		{
			name:      "explicit broadcast clears recipients",
			toAgent:   "codex",
			toAgents:  []string{"doubao-app"},
			broadcast: true,
			wantStr:   "",
			wantList:  []string{},
		},
		{
			name:     "comma and whitespace strings split and lowercased",
			toAgent:  " @agy-app, WorkBuddy-App ",
			toAgents: []string{"doubao-app,  agy-app", "codex  claude"},
			wantStr:  "agy-app,workbuddy-app,doubao-app,codex,claude",
			wantList: []string{"agy-app", "workbuddy-app", "doubao-app", "codex", "claude"},
		},
		{
			name:     "no recipient means broadcast",
			wantStr:  "",
			wantList: []string{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotStr, gotList := resolveRoomRecipients(tc.toAgent, tc.toAgents, tc.broadcast)
			if gotStr != tc.wantStr {
				t.Fatalf("to_agent = %q, want %q", gotStr, tc.wantStr)
			}
			if !reflect.DeepEqual(gotList, tc.wantList) {
				t.Fatalf("to_agents = %#v, want %#v", gotList, tc.wantList)
			}
		})
	}
}