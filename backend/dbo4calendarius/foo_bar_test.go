package dbo4calendarius

import "testing"

func TestNewFooBarKey(t *testing.T) {
	if k := NewFooBarKey("space1", "f1"); k == nil {
		t.Fatal("nil key")
	}
}
