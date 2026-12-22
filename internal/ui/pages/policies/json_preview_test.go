package policies

import "testing"

func TestReadOnlyJSONPreviewPreservesUnknownAndRepeatedFields(t *testing.T) {
	rows, err := jsonPreview([]byte(`{"proxy-groups":[{"type":"fallback","unknown":{"one":9007199254740993,"one":null}}],"empty":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	values := []string{}
	for _, row := range rows {
		if row.path.String() == `$["proxy-groups"][0]["unknown"]["one"]` {
			values = append(values, row.value)
		}
	}
	if len(values) != 2 || values[0] != "9007199254740993" || values[1] != "null" {
		t.Fatalf("lost values: %v", values)
	}
	if rows[len(rows)-1].path.String() != `$["empty"]` {
		t.Fatal("missing empty array")
	}
}
