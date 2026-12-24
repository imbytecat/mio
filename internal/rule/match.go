package rule

import (
	"net/netip"
	"strings"
)

// Query is a connection as far as it is known without the device it is made
// on.
type Query struct {
	// Host is the name asked for, in lower case; "" for an address.
	Host string
	// IP is the address, if it is known.
	IP      netip.Addr
	Port    uint16
	Network string // tcp or udp
}

// Matches reports whether a connection meets a condition on its name, its
// address, its port or its protocol. Conditions on anything else, and those
// that need more to tell than the connection, never do.
func (r Rule) Matches(q Query) bool {
	switch r.Type {
	case Domain:
		return q.Host == r.Value
	case DomainSuffix:
		rest, ok := strings.CutSuffix(q.Host, r.Value)
		return ok && (rest == "" || strings.HasSuffix(rest, "."))
	case DomainKeyword:
		return strings.Contains(q.Host, r.Value)
	case DomainWildcard:
		return glob(r.Value, q.Host)
	case DomainPattern:
		return matchPattern(r.Value, q.Host)
	case DomainRegex:
		re, err := compile(r.Value)
		if err != nil {
			return false
		}
		ok, _ := re.MatchString(q.Host)
		return ok
	case IPCIDR:
		p, err := netip.ParsePrefix(r.Value)
		return err == nil && p.Contains(q.IP.Unmap())
	case "IP-SUFFIX":
		p, err := netip.ParsePrefix(r.Value)
		return err == nil && sameEnd(p.Addr(), q.IP.Unmap(), p.Bits())
	case DstPort:
		list, _ := Ranges(r.Value)
		for _, ports := range list {
			if ports.From <= uint32(q.Port) && uint32(q.Port) <= ports.To {
				return true
			}
		}
	case Network:
		return strings.EqualFold(r.Value, q.Network)
	}
	return false
}

// glob reports whether text is what a pattern describes, in which "*" is any
// text and "?" one character.
func glob(pattern, text string) bool {
	// Where to go on when what follows the last "*" does not fit: the "*"
	// takes one character more.
	star, from := -1, 0
	p, t := 0, 0
	for t < len(text) {
		switch {
		case p < len(pattern) && pattern[p] == '*':
			star, from = p, t
			p++
		case p < len(pattern) && (pattern[p] == '?' || pattern[p] == text[t]):
			p, t = p+1, t+1
		case star >= 0:
			from++
			p, t = star+1, from
		default:
			return false
		}
	}
	return strings.Trim(pattern[p:], "*") == ""
}

// matchPattern reports whether a name is one of a DomainPattern.
func matchPattern(pattern, host string) bool {
	below, self := false, true
	if rest, ok := strings.CutPrefix(pattern, "+."); ok {
		pattern, below = rest, true
	} else if rest, ok := strings.CutPrefix(pattern, "."); ok {
		pattern, below, self = rest, true, false
	}
	for {
		label, rest, more := cutLast(pattern)
		own, hostRest, hostMore := cutLast(host)
		if label != "*" && label != own || own == "" {
			return false
		}
		switch {
		case more && !hostMore:
			return false
		case !more && !hostMore:
			return self
		case !more:
			return below
		}
		pattern, host = rest, hostRest
	}
}

// cutLast takes the last label off a name.
func cutLast(name string) (label, rest string, more bool) {
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return name, "", false
	}
	return name[i+1:], name[:i], true
}

// sameEnd reports whether two addresses have the last bits in common.
func sameEnd(a, b netip.Addr, bits int) bool {
	x, y := a.AsSlice(), b.AsSlice()
	if len(x) != len(y) {
		return false
	}
	for i := len(x) - 1; i >= 0 && bits > 0; i-- {
		diff := x[i] ^ y[i]
		if bits < 8 {
			diff <<= 8 - bits
		}
		if diff != 0 {
			return false
		}
		bits -= 8
	}
	return true
}
