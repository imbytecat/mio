package service

import "testing"

func TestReorderSectionsAndCreateOnDrop(t *testing.T) {
	s := ruleSetService(t)
	p := newTestPanel(t, s)
	before := s.read().doc.Sections
	p.save(Change{Base: 1, Route: &RouteEdit{Action: "move", Section: "protected", NewSection: "New", Position: new(0)}})
	groups := s.read().doc.Sections
	if len(groups) != 4 || len(groups[0].Routes) != 0 || len(groups[1].Routes) != 1 || !groups[1].BeforeOverrides || groups[1].Routes[0].Set != "OldList" || len(before[0].Routes) != 1 {
		t.Fatal("dragging to a new group lost a rule or changed its priority")
	}
	key := groups[1].Name
	p.save(Change{Base: 2, Section: &SectionEdit{Action: "rename", Name: key, Title: "Renamed"}})
	p.save(Change{Base: 3, Section: &SectionEdit{Action: "move", Name: key, Destination: "empty"}})
	after := s.read().doc.Sections
	if after[3].Title != "Renamed" || after[3].BeforeOverrides || after[3].Routes[0].Target != "REJECT" || groups[1].Title != "New" {
		t.Fatal("moving group lost its contents or modified previous version")
	}
	if _, err := s.preview(t.Context(), Change{Base: 4, Section: &SectionEdit{Action: "delete", Name: key}}); err == nil {
		t.Fatal("allowed deletion of a nonempty group")
	}
	p.save(Change{Base: 4, Section: &SectionEdit{Action: "delete", Name: "protected"}})
	p.save(Change{Base: 5, Section: &SectionEdit{Action: "insert", Title: "Office"}})
	after = s.read().doc.Sections
	if after[0].Name != "normal" || after[3].Title != "Office" {
		t.Fatal("empty group changes damaged order")
	}
}
