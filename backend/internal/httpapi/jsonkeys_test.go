package httpapi

import (
	"encoding/json"
	"testing"
)

func TestNormalizeJSONKeys(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"snake unchanged", `{"project_id":1,"folder":"a"}`, `{"project_id":1,"folder":"a"}`},
		{"camelCase", `{"projectId":1}`, `{"project_id":1}`},
		{"camelCase acronym", `{"projectID":1}`, `{"project_id":1}`},
		{"PascalCase", `{"ProjectId":1}`, `{"project_id":1}`},
		{"leading acronym", `{"HTMLTitle":"x"}`, `{"html_title":"x"}`},
		{"kebab-case", `{"project-id":1}`, `{"project_id":1}`},
		{"upper snake", `{"PROJECT_ID":1}`, `{"project_id":1}`},
		{"mixed snake", `{"Project_Id":1}`, `{"project_id":1}`},
		{"digit boundary", `{"version2Name":1}`, `{"version2_name":1}`},
		{"values untouched", `{"titleText":"camelCase-Value","content":"a\"b:c"}`, `{"title_text":"camelCase-Value","content":"a\"b:c"}`},
		{"value followed by colon in string", `{"a":"x","b":"Key: y"}`, `{"a":"x","b":"Key: y"}`},
		{"nested and arrays", `{"outerKey":[{"innerKey":true}],"x":{"deepKey":null}}`, `{"outer_key":[{"inner_key":true}],"x":{"deep_key":null}}`},
		{"whitespace before colon", "{\"folderName\" \n : \"a\"}", "{\"folder_name\" \n : \"a\"}"},
		{"escaped key left alone", `{"project\u0049d":1}`, `{"project\u0049d":1}`},
		{"array of strings", `["fooBar","bazQux"]`, `["fooBar","bazQux"]`},
		{"unterminated", `{"fooBar`, `{"fooBar`},
		{"empty", ``, ``},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(normalizeJSONKeys([]byte(tt.in))); got != tt.want {
				t.Errorf("normalizeJSONKeys(%s) = %s, want %s", tt.in, got, tt.want)
			}
		})
	}
}

func TestNormalizeJSONKeysNoCopy(t *testing.T) {
	in := []byte(`{"project_id":1,"title":"Hello World"}`)
	if got := normalizeJSONKeys(in); &got[0] != &in[0] {
		t.Error("snake_case input was copied")
	}
}

func TestNormalizeJSONKeysDecodes(t *testing.T) {
	var v struct {
		ProjectID int64  `json:"project_id"`
		Folder    string `json:"folder"`
	}
	if err := json.Unmarshal(normalizeJSONKeys([]byte(`{"projectId":7,"Folder":"api/v2"}`)), &v); err != nil {
		t.Fatal(err)
	}
	if v.ProjectID != 7 || v.Folder != "api/v2" {
		t.Errorf("got %+v", v)
	}
}

func BenchmarkNormalizeJSONKeys(b *testing.B) {
	body := []byte(`{"title":"Notes","project_id":3,"folder":"api","content":"# Heading\n\nSome text with \"quotes\" and key: value pairs.\n"}`)
	b.ReportAllocs()
	for b.Loop() {
		normalizeJSONKeys(body)
	}
}
