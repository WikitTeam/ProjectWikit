package page

import "testing"

func TestContextClaim(t *testing.T) {
	c := NewContext(nil, nil, nil, nil)
	if !c.Claim("poll:1:a") {
		t.Error(`Claim("poll:1:a") = false, want true`)
	}
	if c.Claim("poll:1:a") {
		t.Error(`second Claim("poll:1:a") = true, want false`)
	}
	nested := c.CloneWith(nil, nil, nil, nil)
	if nested.Claim("poll:1:a") {
		t.Error(`nested Claim("poll:1:a") = true, want false`)
	}
	if !nested.Claim("poll:1:b") {
		t.Error(`nested Claim("poll:1:b") = false, want true`)
	}
	if c.Claim("poll:1:b") {
		t.Error(`Claim("poll:1:b") after nested claim = true, want false`)
	}
}
