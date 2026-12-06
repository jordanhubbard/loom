package tasks

import (
	"fmt"
	"sort"
	"time"

	"github.com/jordanhubbard/loom/pkg/models"
)

// PatchFromMap converts the loose field map spoken by the HTTP API and
// agent actions into a typed Patch. Unknown keys and wrong types are
// errors: a silently dropped field is how tags and deadlines used to vanish.
func PatchFromMap(m map[string]interface{}) (Patch, error) {
	var p Patch
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := m[k]
		var err error
		switch k {
		case "title":
			p.Title, err = strPtr(k, v)
		case "description":
			p.Description, err = strPtr(k, v)
		case "type":
			p.Type, err = strPtr(k, v)
		case "assigned_to":
			p.AssignedTo, err = strPtr(k, v)
		case "parent":
			p.Parent, err = strPtr(k, v)
		case "comment", "reason", "close_reason":
			var s *string
			if s, err = strPtr(k, v); err == nil && s != nil {
				if p.Comment != "" {
					p.Comment += "\n\n"
				}
				p.Comment += *s
			}
		case "status":
			var s *string
			if s, err = strPtr(k, v); err == nil && s != nil {
				st := models.TaskStatus(*s)
				if !validStatus(st) {
					err = fmt.Errorf("status %q is not one of open, in_progress, blocked, closed", *s)
				}
				p.Status = &st
			}
		case "priority":
			var pr models.TaskPriority
			if pr, err = toPriority(v); err == nil {
				p.Priority = &pr
			}
		case "tags":
			p.Tags, err = strSlice(k, v)
		case "blocked_by":
			p.BlockedBy, err = strSlice(k, v)
		case "blocks":
			p.Blocks, err = strSlice(k, v)
		case "related_to":
			p.RelatedTo, err = strSlice(k, v)
		case "children":
			p.Children, err = strSlice(k, v)
		case "context":
			p.Context, err = strMap(k, v)
		case "due_date":
			switch d := v.(type) {
			case nil:
				p.ClearDue = true
			case *time.Time:
				if d == nil {
					p.ClearDue = true
				} else {
					p.DueDate = d
				}
			case time.Time:
				p.DueDate = &d
			case string:
				if d == "" {
					p.ClearDue = true
					break
				}
				t, perr := time.Parse(time.RFC3339, d)
				if perr != nil {
					err = fmt.Errorf("due_date %q: want RFC3339", d)
				} else {
					p.DueDate = &t
				}
			default:
				err = fmt.Errorf("due_date: unsupported type %T", v)
			}
		case "clear_due_date":
			if b, ok := v.(bool); ok && b {
				p.ClearDue = true
			}
		case "project_id":
			err = fmt.Errorf("project_id can't change: a task lives in its project's tracker")
		default:
			err = fmt.Errorf("unknown task field %q", k)
		}
		if err != nil {
			return Patch{}, err
		}
	}
	return p, nil
}

func validStatus(s models.TaskStatus) bool {
	switch s {
	case models.TaskStatusOpen, models.TaskStatusInProgress, models.TaskStatusBlocked, models.TaskStatusClosed:
		return true
	}
	return false
}

func strPtr(k string, v interface{}) (*string, error) {
	switch s := v.(type) {
	case string:
		return &s, nil
	case models.TaskStatus:
		str := string(s)
		return &str, nil
	case nil:
		empty := ""
		return &empty, nil
	}
	return nil, fmt.Errorf("%s: want a string, got %T", k, v)
}

func toPriority(v interface{}) (models.TaskPriority, error) {
	var n int
	switch p := v.(type) {
	case models.TaskPriority:
		n = int(p)
	case int:
		n = p
	case int64:
		n = int(p)
	case float64:
		n = int(p)
	default:
		return 0, fmt.Errorf("priority: want 0-3, got %T", v)
	}
	if n < 0 || n > 3 {
		return 0, fmt.Errorf("priority %d out of range 0-3", n)
	}
	return models.TaskPriority(n), nil
}

func strSlice(k string, v interface{}) (*[]string, error) {
	switch s := v.(type) {
	case []string:
		out := append([]string(nil), s...)
		return &out, nil
	case []interface{}:
		out := make([]string, 0, len(s))
		for _, x := range s {
			str, ok := x.(string)
			if !ok {
				return nil, fmt.Errorf("%s: want strings, got %T", k, x)
			}
			out = append(out, str)
		}
		return &out, nil
	case nil:
		out := []string{}
		return &out, nil
	}
	return nil, fmt.Errorf("%s: want a list of strings, got %T", k, v)
}

func strMap(k string, v interface{}) (map[string]string, error) {
	switch m := v.(type) {
	case map[string]string:
		return m, nil
	case map[string]interface{}:
		out := make(map[string]string, len(m))
		for key, x := range m {
			switch s := x.(type) {
			case string:
				out[key] = s
			case nil:
				out[key] = ""
			default:
				out[key] = fmt.Sprint(s)
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("%s: want a string map, got %T", k, v)
}

// FilterFromMap converts the legacy filter map (project_id, status, type,
// assigned_to, tags) into a Filter.
func FilterFromMap(m map[string]interface{}) (Filter, error) {
	var f Filter
	for k, v := range m {
		switch k {
		case "project_id":
			s, _ := v.(string)
			f.ProjectID = s
		case "status":
			switch s := v.(type) {
			case models.TaskStatus:
				f.Statuses = []models.TaskStatus{s}
			case string:
				if s != "" {
					f.Statuses = []models.TaskStatus{models.TaskStatus(s)}
				}
			case []models.TaskStatus:
				f.Statuses = s
			default:
				return f, fmt.Errorf("status filter: unsupported type %T", v)
			}
		case "type":
			s, _ := v.(string)
			f.Type = s
		case "assigned_to":
			s, ok := v.(string)
			if !ok {
				return f, fmt.Errorf("assigned_to filter: want a string, got %T", v)
			}
			f.AssignedTo = &s
		case "tags":
			ts, err := strSlice(k, v)
			if err != nil {
				return f, err
			}
			f.Tags = *ts
		case "all", "include_closed":
			b, _ := v.(bool)
			f.AllStatus = b
		case "limit":
			switch n := v.(type) {
			case int:
				f.Limit = n
			case float64:
				f.Limit = int(n)
			}
		default:
			return f, fmt.Errorf("unknown task filter %q", k)
		}
	}
	return f, nil
}

// ListTasks lists with a legacy filter map.
func (s *Service) ListTasks(filters map[string]interface{}) ([]*models.Task, error) {
	f, err := FilterFromMap(filters)
	if err != nil {
		return nil, err
	}
	return s.List(f)
}
