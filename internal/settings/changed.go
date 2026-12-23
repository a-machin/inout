package settings

import "reflect"

// Changed reports whether s is anything but its default in from. For view and
// edit it looks for nvim on this computer, so it isn't for drawing.
func (s Setting) Changed(from Settings) bool {
	v, def := reflect.ValueOf(s.Value(from)), reflect.ValueOf(s.Default())
	if s.Kind == Table && v.Len() == 0 {
		return def.Len() != 0 // none is none, whether or not it's in the file
	}
	return !reflect.DeepEqual(v.Interface(), def.Interface())
}
