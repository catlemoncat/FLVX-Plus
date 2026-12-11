package weighted

import (
	"reflect"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		s    string
		n    int
		want []int
		bad  bool
	}{
		{"fifo", 2, nil, false}, {"round", 2, nil, false}, {"weighted:5,2", 2, []int{5, 2}, false},
		{"weighted: 5, 2", 2, []int{5, 2}, false}, {"weighted:1", 1, nil, true},
		{"weighted:5,2", 3, nil, true}, {"weighted:0,2", 2, nil, true}, {"weighted:-1,2", 2, nil, true},
		{"weighted:1001,2", 2, nil, true}, {"weighted:1.5,2", 2, nil, true}, {"weighted:1,", 2, nil, true},
		{"weighted:" + strings.Repeat("1,", 60) + "1", 61, nil, true},
	} {
		got, err := Parse(tc.s, tc.n)
		if (err != nil) != tc.bad || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: %v %v", tc.s, got, err)
		}
	}
}
func TestApply(t *testing.T) {
	nodes := []map[string]interface{}{{"name": "a", "addr": "[::1]:123", "metadata": map[string]interface{}{"other": true}}, {"name": "b", "addr": "127.0.0.1:456"}}
	s, err := Apply("weighted:5,2", nodes)
	if err != nil || s != "rand" {
		t.Fatal(s, err)
	}
	if !reflect.DeepEqual(nodes[0]["metadata"], map[string]interface{}{"other": true, "weight": 5}) || nodes[1]["metadata"].(map[string]interface{})["weight"] != 2 || nodes[0]["addr"] != "[::1]:123" {
		t.Fatal(nodes)
	}
}
func TestLegacyUnchanged(t *testing.T) {
	nodes := []map[string]interface{}{{"addr": "127.0.0.1:1"}, {"addr": "127.0.0.1:2"}}
	for _, s := range []string{"fifo", "round", "rand", "hash"} {
		got, err := Apply(s, nodes)
		if err != nil || got != s || len(nodes[0]) != 1 {
			t.Fatal(got, err, nodes)
		}
	}
}
func TestInvalidNoMutation(t *testing.T) {
	nodes := []map[string]interface{}{{"addr": "a"}, {"addr": "b"}}
	if _, err := Apply("weighted:1,0", nodes); err == nil || len(nodes[0]) != 1 {
		t.Fatal(err, nodes)
	}
}

func TestHopWeights(t *testing.T) {
	for _, tc := range []struct {
		s    []string
		want []int
		bad  bool
	}{
		{[]string{"round", "round"}, nil, false}, {[]string{"w:5", "w:2"}, []int{5, 2}, false}, {[]string{"w:1"}, []int{1}, false}, {[]string{"w:1", "round"}, nil, true}, {[]string{"w:0"}, nil, true}, {[]string{"w:1001"}, nil, true}, {[]string{"w:"}, nil, true}, {[]string{"w:1.2"}, nil, true},
	} {
		got, err := HopWeights(tc.s)
		if (err != nil) != tc.bad || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%v: %v %v", tc.s, got, err)
		}
	}
}
