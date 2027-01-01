package pdfdom

import "errors"

type (
	ElemTable    struct{ baseElementNode }
	ElemColgroup struct{ baseElementNode }
	ElemCol      struct{ baseElementNode }
	ElemThead    struct{ baseElementNode }
	ElemTbody    struct{ baseElementNode }
	ElemTr       struct{ baseElementNode }
	ElemTd       struct{ baseElementNode }
	ElemTh       struct{ baseElementNode }
)

func (*ElemTable) isPDFNode()    {}
func (*ElemColgroup) isPDFNode() {}
func (*ElemCol) isPDFNode()      {}
func (*ElemThead) isPDFNode()    {}
func (*ElemTbody) isPDFNode()    {}
func (*ElemTr) isPDFNode()       {}
func (*ElemTd) isPDFNode()       {}
func (*ElemTh) isPDFNode()       {}

func (e *ElemTable) ElementType() string    { return "table" }
func (e *ElemColgroup) ElementType() string { return "colgroup" }
func (e *ElemCol) ElementType() string      { return "col" }
func (e *ElemThead) ElementType() string    { return "thead" }
func (e *ElemTbody) ElementType() string    { return "tbody" }
func (e *ElemTr) ElementType() string       { return "tr" }
func (e *ElemTd) ElementType() string       { return "td" }
func (e *ElemTh) ElementType() string       { return "th" }

func NewElemTable() *ElemTable {
	n := &ElemTable{}
	n.owner = n
	return n
}

func NewElemColgroup() *ElemColgroup {
	n := &ElemColgroup{}
	n.owner = n
	return n
}

func NewElemCol() *ElemCol {
	n := &ElemCol{}
	n.owner = n
	return n
}

func NewElemThead() *ElemThead {
	n := &ElemThead{}
	n.owner = n
	return n
}

func NewElemTbody() *ElemTbody {
	n := &ElemTbody{}
	n.owner = n
	return n
}

func NewElemTr() *ElemTr {
	n := &ElemTr{}
	n.owner = n
	return n
}

func NewElemTd() *ElemTd {
	n := &ElemTd{}
	n.owner = n
	return n
}

func NewElemTh() *ElemTh {
	n := &ElemTh{}
	n.owner = n
	return n
}

func (e *ElemTable) validateChild(child PDFNode) error {
	switch child.(type) {
	case *ElemColgroup, *ElemThead, *ElemTbody, *ElemTr:
		return nil
	default:
		return errors.New("table child must be ElemColgroup, ElemThead, ElemTbody, or ElemTr")
	}
}

func (e *ElemColgroup) validateChild(child PDFNode) error {
	if _, ok := child.(*ElemCol); ok {
		return nil
	}
	return errors.New("colgroup child must be ElemCol")
}

func (e *ElemCol) validateChild(_ PDFNode) error {
	return errors.New("col may not have children")
}

func (e *ElemThead) validateChild(child PDFNode) error {
	if _, ok := child.(*ElemTr); ok {
		return nil
	}
	return errors.New("thead child must be ElemTr")
}

func (e *ElemTbody) validateChild(child PDFNode) error {
	if _, ok := child.(*ElemTr); ok {
		return nil
	}
	return errors.New("tbody child must be ElemTr")
}

func (e *ElemTr) validateChild(child PDFNode) error {
	switch child.(type) {
	case *ElemTd, *ElemTh:
		return nil
	}
	return errors.New("tr child must be ElemTd or ElemTh")
}

func (e *ElemTd) validateChild(child PDFNode) error {
	switch child.(type) {
	case PDFElementNode, *PDFTextNode:
		return nil
	default:
		return errors.New("td child must be PDFElementNode or PDFTextNode")
	}
}

func (e *ElemTh) validateChild(child PDFNode) error {
	switch child.(type) {
	case PDFElementNode, *PDFTextNode:
		return nil
	default:
		return errors.New("th child must be PDFElementNode or PDFTextNode")
	}
}
