package rubyre

// mustCall is the set of groups every match path through n calls.
func mustCall(n node) map[int]bool {
	switch x := n.(type) {
	case *callNode:
		return map[int]bool{x.num: true}
	case catNode:
		out := map[int]bool{}
		for _, it := range x {
			for g := range mustCall(it) {
				out[g] = true
			}
		}
		return out
	case altNode:
		var out map[int]bool
		for i, it := range x {
			m := mustCall(it)
			if i == 0 {
				out = m
				continue
			}
			for g := range out {
				if !m[g] {
					delete(out, g)
				}
			}
		}
		return out
	case *groupNode:
		return mustCall(x.body)
	case *ncGroup:
		return mustCall(x.body)
	case *atomicNode:
		return mustCall(x.body)
	case *lookNode:
		if x.negat {
			return nil
		}
		return mustCall(x.body)
	case *repeatNode:
		if x.min == 0 {
			return nil
		}
		return mustCall(x.body)
	case *condNode:
		a, b := mustCall(x.yes), mustCall(x.no)
		for g := range a {
			if !b[g] {
				delete(a, g)
			}
		}
		return a
	}
	return nil
}

// checkMandatoryRecursion rejects a group that cannot match without calling itself, directly or through
// other groups, because such a pattern never ends.
func (c *compiler) checkMandatoryRecursion(root node) {
	if len(c.p.calls) == 0 {
		return
	}
	body := func(id int) node {
		if id == 0 {
			return root
		}
		return c.groupByID[id].body
	}
	ids := []int{0}
	for id := range c.groupByID {
		ids = append(ids, id)
	}
	for _, id := range ids {
		seen := map[int]bool{}
		queue := []int{}
		for g := range mustCall(body(id)) {
			queue = append(queue, g)
		}
		for len(queue) > 0 {
			g := queue[0]
			queue = queue[1:]
			if seen[g] {
				continue
			}
			seen[g] = true
			for h := range mustCall(body(g)) {
				queue = append(queue, h)
			}
		}
		if seen[id] {
			c.fail("never ending recursion")
		}
	}
}
