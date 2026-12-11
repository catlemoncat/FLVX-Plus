package weightplan

import (
	"errors"
	"testing"
	"time"
)

func TestShadowObserve(t *testing.T) {
	c, e := ParseShadow(`{"groups":[{"name":"lab","request":{"policy":"quota","members":[{"nodeId":1,"capacityMbps":200},{"nodeId":2,"capacityMbps":500}]}}]}`)
	if e != nil {
		t.Fatal(e)
	}
	calls := 0
	v := Observe(c, func(m []Member) (map[int64]Sample, error) { calls++; return nil, errors.New("unavailable") }, time.Now())
	if calls != 1 || v.Mode != "observe" || v.Groups[0].Problem == "" || v.Groups[0].Result != nil {
		t.Fatal(v)
	}
	if _, e = ParseShadow(`{"groups":[],"apply":true}`); e == nil {
		t.Fatal("accepted write config")
	}
	v = Observe(ShadowConfig{}, nil, time.Now())
	if v.Mode != "off" {
		t.Fatal(v)
	}
}
