package lexicon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bluesky-social/indigo/atproto/syntax"
)

type permissionParam struct {
	multiple bool
	required bool
	valid    func(string) bool
}

func validNSID(value string) bool {
	_, err := syntax.ParseNSID(value)
	return err == nil
}

func oneOf(values ...string) func(string) bool {
	return func(value string) bool { return slices.Contains(values, value) }
}

var permissionSchemas = map[string]map[string]permissionParam{
	"repo": {
		"collection": {multiple: true, required: true, valid: validNSID},
		"action":     {multiple: true, valid: oneOf("create", "update", "delete")},
	},
	"space": {
		"spaceType": {required: true, valid: validNSID},
		"authority": {valid: func(value string) bool {
			_, err := syntax.ParseDID(value)
			return value == "self" || err == nil
		}},
		"skey": {valid: func(value string) bool {
			_, err := syntax.ParseRecordKey(value)
			return err == nil
		}},
		"collection": {multiple: true, valid: validNSID},
		"action":     {multiple: true, valid: oneOf("read_self", "read", "create", "update", "delete")},
		"manage":     {multiple: true, valid: oneOf("create", "update", "delete")},
	},
}

func readLexicon(t *testing.T, nsid string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "lexicons", filepath.Join(strings.Split(nsid, ".")...)+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func mainDef(doc map[string]any) map[string]any {
	defs, _ := doc["defs"].(map[string]any)
	main, _ := defs["main"].(map[string]any)
	return main
}

func stringList(value any) ([]string, bool) {
	list, ok := value.([]any)
	if !ok || len(list) == 0 {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func TestEveryPermissionInTheSetParsesAsTheReferencePDSParsesIt(t *testing.T) {
	set := mainDef(readLexicon(t, "blue.morgen.access"))
	if set["type"] != "permission-set" {
		t.Fatalf("blue.morgen.access main type = %v, want permission-set", set["type"])
	}
	permissions, _ := set["permissions"].([]any)
	if len(permissions) == 0 {
		t.Fatal("blue.morgen.access lists no permissions")
	}
	for i, raw := range permissions {
		permission, _ := raw.(map[string]any)
		resource, _ := permission["resource"].(string)
		schema, known := permissionSchemas[resource]
		if permission["type"] != "permission" || !known {
			t.Errorf("permission %d: type %v, resource %q; the PDS grants only repo and space permissions here", i, permission["type"], resource)
			continue
		}
		for key, value := range permission {
			if key == "type" || key == "resource" {
				continue
			}
			param, ok := schema[key]
			if !ok {
				t.Errorf("permission %d (%s): unknown key %q; the PDS skips the whole permission without an error", i, resource, key)
				continue
			}
			values := []string{}
			if param.multiple {
				list, ok := stringList(value)
				if !ok {
					t.Errorf("permission %d (%s): %s = %v, want a non-empty list of strings", i, resource, key, value)
					continue
				}
				values = list
			} else if s, ok := value.(string); ok {
				values = append(values, s)
			} else {
				t.Errorf("permission %d (%s): %s = %v, want one string", i, resource, key, value)
				continue
			}
			for _, v := range values {
				if !param.valid(v) {
					t.Errorf("permission %d (%s): %s value %q is not one the PDS accepts", i, resource, key, v)
				}
			}
		}
		for key, param := range schema {
			if _, present := permission[key]; param.required && !present {
				t.Errorf("permission %d (%s): missing required %q", i, resource, key)
			}
		}
		granted, _ := stringList(permission["collection"])
		if resource == "space" {
			spaceType, _ := permission["spaceType"].(string)
			granted = []string{spaceType}
		}
		for _, nsid := range granted {
			if !strings.HasPrefix(nsid, "blue.morgen.") || nsid == "blue.morgen." {
				t.Errorf("permission %d (%s): %q is outside blue.morgen, so the PDS drops it from the set", i, resource, nsid)
			}
		}
	}
}

func TestTheSetGrantsTheReadersOwnSpaceWithItsRecordTypesListed(t *testing.T) {
	space := mainDef(readLexicon(t, Personal))
	collections, _ := stringList(space["collections"])
	title, _ := space["title"].(string)
	if space["type"] != "space" || space["key"] != "literal:self" || title == "" || len(title) > 64 {
		t.Errorf("%s main = type %v, key %v, title %q; want a space keyed literal:self with a title of 1 to 64 characters", Personal, space["type"], space["key"], title)
	}
	if want := []string{Subscription, Save}; !slices.Equal(collections, want) {
		t.Errorf("%s collections = %v, want %v", Personal, collections, want)
	}

	var grant map[string]any
	for _, raw := range mainDef(readLexicon(t, "blue.morgen.access"))["permissions"].([]any) {
		if permission, _ := raw.(map[string]any); permission["resource"] == "space" && permission["spaceType"] == Personal {
			grant = permission
		}
	}
	if grant == nil {
		t.Fatalf("blue.morgen.access grants no %s space", Personal)
	}
	listed, _ := stringList(grant["collection"])
	actions, _ := stringList(grant["action"])
	manage, _ := stringList(grant["manage"])
	if !slices.Equal(listed, collections) {
		t.Errorf("space grant collections = %v, want the space type's %v, so a token refresh never resolves the space type over the network", listed, collections)
	}
	if grant["authority"] != "self" || grant["skey"] != "self" {
		t.Errorf("space grant authority %v, skey %v; want the reader's own self space", grant["authority"], grant["skey"])
	}
	for _, action := range []string{"read", "create", "update", "delete"} {
		if !slices.Contains(actions, action) {
			t.Errorf("space grant actions = %v, missing %q", actions, action)
		}
	}
	if !slices.Contains(manage, "create") {
		t.Errorf("space grant manage = %v, want create so a new reader's first record can create the space", manage)
	}
}
