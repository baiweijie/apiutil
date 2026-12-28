package main

import "strings"

// findWithParent finds an item by ID, returning it and its parent, which is
// nil for a root item.
func findWithParent(items []*item, parent *item, id string) (*item, *item) {
	for _, it := range items {
		if it.ID == id {
			return it, parent
		}
		if k, p := findWithParent(it.Kids, it, id); k != nil {
			return k, p
		}
	}
	return nil, nil
}

func findItem(items []*item, id string) *item {
	it, _ := findWithParent(items, nil, id)
	return it
}

// contains reports whether the item or one of its descendants has the ID.
func contains(it *item, id string) bool {
	if it == nil {
		return false
	}
	if it.ID == id {
		return true
	}
	for _, k := range it.Kids {
		if contains(k, id) {
			return true
		}
	}
	return false
}

func removeKid(items *[]*item, id string) bool {
	for i, it := range *items {
		if it.ID == id {
			*items = append((*items)[:i], (*items)[i+1:]...)
			return true
		}
	}
	return false
}

// allRequests lists every request in the tree, in display order.
func allRequests(items []*item) []*item {
	var out []*item
	for _, it := range items {
		if it.Req != nil {
			out = append(out, it)
		}
		if it.Folder {
			out = append(out, allRequests(it.Kids)...)
		}
	}
	return out
}

// ancestorFolders is the chain of folders containing the item, root first.
func ancestorFolders(items []*item, id string) []*item {
	for _, it := range items {
		if it.ID == id {
			return nil // the item is not its own ancestor
		}
		if it.Folder && contains(it, id) {
			return append([]*item{it}, ancestorFolders(it.Kids, id)...)
		}
	}
	return nil
}

// allFolders lists every folder in the tree, in display order.
func allFolders(items []*item) []*item {
	var out []*item
	for _, it := range items {
		if it.Folder {
			out = append(out, it)
			out = append(out, allFolders(it.Kids)...)
		}
	}
	return out
}

// blankEditor shows no request.
func (a *app) blankEditor() {
	a.sel = nil
	a.name, a.method, a.rawURL = "未命名接口", "GET", ""
	a.syncedURL = ""
	a.query, a.path, a.headers, a.form = nil, nil, nil, nil
	a.bodyType, a.body = "none", ""
	a.bodyNotes, a.respNotes = nil, nil
	a.bodyNoteRows, a.respNoteRows = nil, nil
	a.bodyNoteBody, a.exampleNoteBody = "", ""
	a.resp, a.example, a.exampleDraft, a.sent, a.err = nil, nil, nil, nil, ""
}

// deleteItem removes an item and everything under it.
func (a *app) deleteItem(it *item) {
	_, parent := findWithParent(a.roots, nil, it.ID)
	if parent == nil {
		removeKid(&a.roots, it.ID)
	} else {
		removeKid(&parent.Kids, it.ID)
	}
	if a.sel != nil && contains(it, a.sel.ID) {
		a.blankEditor()
	}
	_ = a.persist()
}

// moveItem moves an item into a folder, or to the root when folder is nil.
func (a *app) moveItem(it *item, folder *item) {
	if folder != nil && (!folder.Folder || folder.ID == it.ID || contains(it, folder.ID)) {
		return // not a folder, or a folder cannot move into itself or its descendants
	}
	_, parent := findWithParent(a.roots, nil, it.ID)
	if parent == nil {
		removeKid(&a.roots, it.ID)
	} else {
		removeKid(&parent.Kids, it.ID)
	}
	if folder == nil {
		a.roots = append(a.roots, it)
	} else {
		folder.Kids = append(folder.Kids, it)
		folder.Open = true
	}
	_ = a.persist()
}

// addRequestTo creates a request in the folder and returns it.
func (a *app) addRequestTo(folder *item) *item {
	it := &item{ID: a.newID(), Req: &request{
		name: "未命名接口", method: "GET", bodyType: "none",
		query: []param{{On: true}},
	}}
	if folder == nil {
		a.roots = append(a.roots, it)
	} else {
		folder.Kids = append(folder.Kids, it)
		folder.Open = true
	}
	return it
}

// addFolderTo creates a folder in the folder.
func (a *app) addFolderTo(folder *item) *item {
	it := &item{ID: a.newID(), Name: "新建文件夹", Folder: true, Open: true}
	if folder == nil {
		a.roots = append(a.roots, it)
	} else {
		folder.Kids = append(folder.Kids, it)
		folder.Open = true
	}
	_ = a.persist()
	return it
}

// moveRelative inserts an item before or after a sibling.
func (a *app) moveRelative(dragged, target *item, after bool) {
	_, dp := findWithParent(a.roots, nil, dragged.ID)
	if dp == nil {
		removeKid(&a.roots, dragged.ID)
	} else {
		removeKid(&dp.Kids, dragged.ID)
	}
	_, tp := findWithParent(a.roots, nil, target.ID)
	siblings := &a.roots
	if tp != nil {
		siblings = &tp.Kids
	}
	for i, sib := range *siblings {
		if sib.ID == target.ID {
			at := i
			if after {
				at = i + 1
			}
			*siblings = append(*siblings, nil)
			copy((*siblings)[at+1:], (*siblings)[at:])
			(*siblings)[at] = dragged
			break
		}
	}
	_ = a.persist()
}

// dropOnRow handles a tree item dropped on another: into a folder, or before
// or after a sibling.
func (a *app) dropOnRow(target *item, draggedID string, after bool) {
	dragged := findItem(a.roots, draggedID)
	if dragged == nil || dragged == target || contains(dragged, target.ID) {
		return
	}
	if target.Folder {
		a.moveItem(dragged, target)
		return
	}
	a.moveRelative(dragged, target, after)
}

// startRename puts the item's name into an inline editor.
func (a *app) startRename(it *item) {
	a.renaming = it
	if it.Req != nil {
		a.renameText = it.Req.name
	} else {
		a.renameText = it.Name
	}
}

// commitRename applies the inline editor and saves.
func (a *app) commitRename() {
	it := a.renaming
	if it == nil {
		return
	}
	if name := strings.TrimSpace(a.renameText); name != "" {
		if it.Req != nil {
			it.Req.name = name
			if it == a.sel {
				a.name = name
			}
		} else {
			it.Name = name
		}
	}
	a.renaming = nil
	_ = a.persist()
}

// cancelRename drops the inline editor.
func (a *app) cancelRename() {
	a.renaming = nil
}

// closeTab closes the current request's tab and opens a neighbour.
func (a *app) closeTab() {
	if a.sel == nil {
		return
	}
	reqs := allRequests(a.roots)
	idx := -1
	for i, it := range reqs {
		if it == a.sel {
			idx = i
			break
		}
	}
	var next *item
	switch {
	case idx > 0:
		next = reqs[idx-1]
	case idx == 0 && len(reqs) > 1:
		next = reqs[1]
	}
	if next == nil {
		a.blankEditor()
		return
	}
	a.activate(next)
}

// envVars is the current environment's variables.
func (a *app) envVars() map[string]string {
	m := map[string]string{}
	for _, e := range a.environments {
		if e.Name == a.currentEnv {
			for _, v := range e.Vars {
				m[v.Name] = v.Value
			}
		}
	}
	return m
}

// substitute replaces {{name}} with the current environment's variables.
func (a *app) substitute(s string) string {
	for k, v := range a.envVars() {
		s = strings.ReplaceAll(s, "{{"+k+"}}", v)
	}
	return s
}
