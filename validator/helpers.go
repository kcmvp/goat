package validator

import (
	"time"
)

func isGreaterThan[T Number | time.Time](a, b T) bool {
	switch any(a).(type) {
	case time.Time:
		ta := any(a).(time.Time)
		tb := any(b).(time.Time)
		return ta.After(tb)
	case uint:
		return any(a).(uint) > any(b).(uint)
	case uint8:
		return any(a).(uint8) > any(b).(uint8)
	case uint16:
		return any(a).(uint16) > any(b).(uint16)
	case uint32:
		return any(a).(uint32) > any(b).(uint32)
	case uint64:
		return any(a).(uint64) > any(b).(uint64)
	case int:
		return any(a).(int) > any(b).(int)
	case int8:
		return any(a).(int8) > any(b).(int8)
	case int16:
		return any(a).(int16) > any(b).(int16)
	case int32:
		return any(a).(int32) > any(b).(int32)
	case int64:
		return any(a).(int64) > any(b).(int64)
	case float32:
		return any(a).(float32) > any(b).(float32)
	case float64:
		return any(a).(float64) > any(b).(float64)
	}
	return false
}

func isLessThan[T Number | time.Time](a, b T) bool {
	switch any(a).(type) {
	case time.Time:
		ta := any(a).(time.Time)
		tb := any(b).(time.Time)
		return ta.Before(tb)
	case uint:
		return any(a).(uint) < any(b).(uint)
	case uint8:
		return any(a).(uint8) < any(b).(uint8)
	case uint16:
		return any(a).(uint16) < any(b).(uint16)
	case uint32:
		return any(a).(uint32) < any(b).(uint32)
	case uint64:
		return any(a).(uint64) < any(b).(uint64)
	case int:
		return any(a).(int) < any(b).(int)
	case int8:
		return any(a).(int8) < any(b).(int8)
	case int16:
		return any(a).(int16) < any(b).(int16)
	case int32:
		return any(a).(int32) < any(b).(int32)
	case int64:
		return any(a).(int64) < any(b).(int64)
	case float32:
		return any(a).(float32) < any(b).(float32)
	case float64:
		return any(a).(float64) < any(b).(float64)
	}
	return false
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
