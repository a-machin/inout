package settings

import "reflect"

// Changed reports whether s is anything but its default, def, in from.
// Default looks for programs on this computer, so it's for the caller to ask
// for once.
func (s Setting) Changed(from Settings, def any) bool {
	v, d := reflect.ValueOf(s.Value(from)), reflect.ValueOf(def)
	if s.Kind == Table && v.Len() == 0 {
		return d.Len() != 0 // none is none, whether or not it's in the file
	}
	return !reflect.DeepEqual(v.Interface(), d.Interface())
}
