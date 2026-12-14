package pairing

import "testing"

func TestStoreNodeName_Saved_ReadsBack(t *testing.T) {
	t.Parallel()
	s := NewStore(t.TempDir())
	if s.NodeName() != "" {
		t.Fatal("want empty before saving")
	}
	if err := s.SaveNodeName("laptop"); err != nil {
		t.Fatal(err)
	}
	if got := s.NodeName(); got != "laptop" {
		t.Errorf("NodeName = %q", got)
	}
}

func TestStoreHub_Saved_ReadsBack(t *testing.T) {
	t.Parallel()
	s := NewStore(t.TempDir())
	if _, ok, err := s.Hub(); ok || err != nil {
		t.Fatalf("before saving: %v %v", ok, err)
	}
	h := Hub{Name: "hub", Addr: "hub.example.com:7443", Token: "t", Fingerprint: "ab"}
	if err := s.SaveHub(h); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := s.Hub(); !ok || err != nil || got != h {
		t.Errorf("Hub = %+v %v %v", got, ok, err)
	}
}
