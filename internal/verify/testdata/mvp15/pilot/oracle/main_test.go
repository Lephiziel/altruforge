package main

import "testing"

func TestSelectTaskBindsOracleToTrustedTaskIdentityAndCandidatePath(t *testing.T) {
	tests := []struct {
		name    string
		taskID  string
		changed []string
		want    string
		wantErr bool
	}{
		{
			name:    "rune task selects rune oracle",
			taskID:  "github:SkinyFlash/altruforge-mvp15-quality-pilot#2",
			changed: []string{"pilot/src/truncate_runes.go"},
			want:    "TestPilotTruncateRunes",
		},
		{
			name:    "whitespace task selects whitespace oracle",
			taskID:  "github:SkinyFlash/altruforge-mvp15-quality-pilot#3",
			changed: []string{"pilot/src/normalize_whitespace.go"},
			want:    "TestPilotNormalizeWhitespace",
		},
		{
			name:    "page range task selects parser oracle",
			taskID:  "github:SkinyFlash/altruforge-mvp15-quality-pilot#4",
			changed: []string{"pilot/src/parse_page_range.go"},
			want:    "TestPilotParsePageRange",
		},
		{
			name:    "other task file cannot select easier oracle",
			taskID:  "github:SkinyFlash/altruforge-mvp15-quality-pilot#2",
			changed: []string{"pilot/src/normalize_whitespace.go"},
			wantErr: true,
		},
		{
			name:    "additional source edit is rejected",
			taskID:  "github:SkinyFlash/altruforge-mvp15-quality-pilot#2",
			changed: []string{"pilot/src/truncate_runes.go", "pilot/src/parse_page_range.go"},
			wantErr: true,
		},
		{
			name:    "unknown task identity is rejected",
			taskID:  "github:SkinyFlash/altruforge-mvp15-quality-pilot#99",
			changed: []string{"pilot/src/truncate_runes.go"},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := selectTask(tt.taskID, tt.changed)
			if (err != nil) != tt.wantErr {
				t.Fatalf("selectTask() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got == nil || got.testName != tt.want {
				t.Fatalf("selectTask() = %#v, want oracle %q", got, tt.want)
			}
		})
	}
}
