package dedup

import (
	"strconv"
	"testing"
)

func TestRemembersAndForgetsTheOldest(t *testing.T) {
	d := New()
	if !d.FirstTime("a") || d.FirstTime("a") {
		t.Fatal("o segundo 'a' deveria ser repetido")
	}
	for i := range MaxRemembered {
		d.FirstTime(strconv.Itoa(i))
	}
	if !d.FirstTime("a") {
		t.Fatal("'a' saiu da memória e deveria contar como novo")
	}
}
