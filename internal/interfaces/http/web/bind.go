package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
)

// BodyParser decodes the request body into out, a pointer to a struct. JSON
// bodies use the json tags; form-encoded and multipart bodies use the form tags.
// Keys written with brackets read like a path: "a[b]" is "a.b", and "a[]" is
// "a".
func (c *Ctx) BodyParser(out any) error {
	if _, err := c.body_(); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return NewError(http.StatusRequestEntityTooLarge)
		}
		return err
	}
	ct := c.contentType()
	switch {
	case strings.HasSuffix(ct, "json"):
		b, err := c.body_()
		if err != nil {
			return err
		}
		return json.Unmarshal(b, out)
	case ct == "application/x-www-form-urlencoded", ct == "multipart/form-data":
		data := map[string][]string{}
		for k, vs := range c.postValues() {
			key, err := bracketKey(k)
			if err != nil {
				return err
			}
			data[key] = append(data[key], vs...)
		}
		return decodeForm(out, data)
	}
	return NewError(http.StatusUnprocessableEntity, "Unprocessable Entity")
}

// bracketKey turns "a[b][c]" into "a.b.c" and drops empty brackets.
func bracketKey(k string) (string, error) {
	if !strings.Contains(k, "[") {
		return k, nil
	}
	var sb strings.Builder
	open := 0
	for i := 0; i < len(k); i++ {
		switch k[i] {
		case '[':
			open++
			if i+1 < len(k) && k[i+1] != ']' {
				sb.WriteByte('.')
			}
		case ']':
			open--
			if open < 0 {
				return "", errors.New("unmatched brackets")
			}
		default:
			sb.WriteByte(k[i])
		}
	}
	if open > 0 {
		return "", errors.New("unmatched brackets")
	}
	return sb.String(), nil
}

// decodeForm fills the struct out from data, matching the form tag (or the
// field name) of each field without regard to case.
func decodeForm(out any, data map[string][]string) error {
	v := reflect.ValueOf(out)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return errors.New("form target must be a pointer to a struct")
	}
	return decodeStruct(v.Elem(), "", data)
}

func decodeStruct(v reflect.Value, prefix string, data map[string][]string) error {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name := f.Name
		if tag := f.Tag.Get("form"); tag != "" {
			name = strings.Split(tag, ",")[0]
			if name == "-" {
				continue
			}
		}
		key := prefix + name
		if norm, err := bracketKey(key); err == nil {
			key = norm // a tag such as "scores[]" names the key the same way a form's is read
		}
		fv := v.Field(i)
		if f.Type.Kind() == reflect.Struct && f.Type.String() != "time.Time" {
			if err := decodeStruct(fv, key+".", data); err != nil {
				return err
			}
			continue
		}
		values, ok := lookup(data, key)
		if !ok {
			continue
		}
		if err := setValue(fv, values); err != nil {
			return fmt.Errorf("field %q: %w", key, err)
		}
	}
	return nil
}

func lookup(data map[string][]string, key string) ([]string, bool) {
	if v, ok := data[key]; ok {
		return v, true
	}
	for k, v := range data {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return nil, false
}

func setValue(fv reflect.Value, values []string) error {
	switch fv.Kind() {
	case reflect.Pointer:
		n := reflect.New(fv.Type().Elem())
		if err := setValue(n.Elem(), values); err != nil {
			return err
		}
		fv.Set(n)
		return nil
	case reflect.Slice:
		out := reflect.MakeSlice(fv.Type(), 0, len(values))
		for _, s := range values {
			e := reflect.New(fv.Type().Elem()).Elem()
			if err := setValue(e, []string{s}); err != nil {
				return err
			}
			out = reflect.Append(out, e)
		}
		fv.Set(out)
		return nil
	}
	if len(values) == 0 {
		return nil
	}
	s := values[len(values)-1]
	switch fv.Kind() {
	case reflect.String:
		fv.SetString(s)
	case reflect.Bool:
		if s == "" {
			fv.SetBool(false)
			return nil
		}
		b, err := parseBool(s)
		if err != nil {
			return err
		}
		fv.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if s == "" {
			return nil
		}
		n, err := strconv.ParseInt(s, 10, fv.Type().Bits())
		if err != nil {
			return err
		}
		fv.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if s == "" {
			return nil
		}
		n, err := strconv.ParseUint(s, 10, fv.Type().Bits())
		if err != nil {
			return err
		}
		fv.SetUint(n)
	case reflect.Float32, reflect.Float64:
		if s == "" {
			return nil
		}
		n, err := strconv.ParseFloat(s, fv.Type().Bits())
		if err != nil {
			return err
		}
		fv.SetFloat(n)
	default:
		return fmt.Errorf("unsupported type %s", fv.Type())
	}
	return nil
}

// parseBool reads the values an HTML form sends for a checkbox as well as true/false.
func parseBool(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "on", "yes":
		return true, nil
	case "off", "no":
		return false, nil
	}
	return strconv.ParseBool(s)
}
