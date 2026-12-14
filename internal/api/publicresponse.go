package api

import (
	"bytes"
	"encoding/json"
)

// Product snapshots occur in several response shapes. Keep vault references out
// of every public catalog, while the common storage serializer preserves them.
// RawMessage retains number precision and leaves unrelated response values alone.
func publicResponseJSON(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil || !bytes.Contains(b, []byte(`"database_profiles"`)) {
		return b, err
	}
	return stripDatabaseProfileReferences(b)
}

func stripDatabaseProfileReferences(b json.RawMessage) (json.RawMessage, error) {
	if len(b) == 0 {
		return b, nil
	}
	switch b[0] {
	case '{':
		var object map[string]json.RawMessage
		if err := json.Unmarshal(b, &object); err != nil {
			return nil, err
		}
		for key, value := range object {
			if key == "database_profiles" && len(value) > 0 && value[0] == '[' {
				var profiles []json.RawMessage
				if err := json.Unmarshal(value, &profiles); err != nil {
					return nil, err
				}
				for i, profile := range profiles {
					if len(profile) > 0 && profile[0] == '{' {
						var fields map[string]json.RawMessage
						if err := json.Unmarshal(profile, &fields); err != nil {
							return nil, err
						}
						delete(fields, "env_id")
						clean, err := json.Marshal(fields)
						if err != nil {
							return nil, err
						}
						profiles[i] = clean
					}
				}
				encoded, err := json.Marshal(profiles)
				if err != nil {
					return nil, err
				}
				object[key] = encoded
				continue
			}
			clean, err := stripDatabaseProfileReferences(value)
			if err != nil {
				return nil, err
			}
			object[key] = clean
		}
		return json.Marshal(object)
	case '[':
		var list []json.RawMessage
		if err := json.Unmarshal(b, &list); err != nil {
			return nil, err
		}
		for i, value := range list {
			clean, err := stripDatabaseProfileReferences(value)
			if err != nil {
				return nil, err
			}
			list[i] = clean
		}
		return json.Marshal(list)
	}
	return b, nil
}
