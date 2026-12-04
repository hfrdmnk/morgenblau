package access

import (
	"errors"
	"fmt"
	"strings"

	"github.com/bluesky-social/indigo/atproto/syntax"
)

type Allowlist map[syntax.DID]struct{}

func (a Allowlist) Allows(did syntax.DID) bool {
	if a == nil {
		return true
	}
	_, ok := a[did]
	return ok
}

func ParseAllowlist(raw string) (Allowlist, error) {
	dids, err := parseDIDs(raw)
	if err != nil {
		return nil, fmt.Errorf("must contain a non-empty comma-separated list of DIDs: %w", err)
	}
	return Allowlist(dids), nil
}

type Admins map[syntax.DID]struct{}

func (a Admins) Includes(did syntax.DID) bool {
	_, ok := a[did]
	return ok
}

func ParseAdmins(raw string) (Admins, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	dids, err := parseDIDs(raw)
	if err != nil {
		return nil, fmt.Errorf("must be a comma-separated list of DIDs: %w", err)
	}
	return Admins(dids), nil
}

func parseDIDs(raw string) (map[syntax.DID]struct{}, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, errors.New("the list is empty")
	}
	dids := make(map[syntax.DID]struct{})
	for part := range strings.SplitSeq(raw, ",") {
		did, err := syntax.ParseDID(strings.TrimSpace(part))
		if err != nil {
			return nil, err
		}
		dids[did] = struct{}{}
	}
	return dids, nil
}
