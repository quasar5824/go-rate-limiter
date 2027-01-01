package ratelimit

import (
	"math"
	"net"
	"net/http"
	"reflect"
	"strconv"
	"time"
)

var limiterType = reflect.TypeOf((*Limiter)(nil)).Elem()

func isNilReflect(v reflect.Value) bool {
	if !v.IsValid() {
		return true
	}
	for {
		switch v.Kind() {
		case reflect.Interface, reflect.Pointer:
			if v.IsNil() {
				return true
			}
			v = v.Elem()
		case reflect.Slice, reflect.Map, reflect.Chan, reflect.Func:
			return v.IsNil()
		default:
			return false
		}
	}
}

func isNilLimiter(l Limiter) bool {
	return isNilReflect(reflect.ValueOf(l))
}

func isNilResponseWriter(w http.ResponseWriter) bool {
	return isNilReflect(reflect.ValueOf(w))
}

func isNilAny(v any) bool {
	return isNilReflect(reflect.ValueOf(v))
}

func sanitizeCost(cost float64) float64 {
	if math.IsNaN(cost) || math.IsInf(cost, 0) {
		return 1
	}
	if cost <= 0 {
		return 0
	}
	return cost
}

func clampedAvailable(l Limiter) float64 {
	if isNilLimiter(l) {
		return 0
	}
	v := l.Available()
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return v
}

func formatCount(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', 0, 64)
}

func reportRateLimitLimit(w http.ResponseWriter, l Limiter) {
	if isNilResponseWriter(w) || isNilLimiter(l) {
		return
	}
	w.Header().Set("X-RateLimit-Limit", formatCount(l.Capacity()))
}

func setRetryAfter(w http.ResponseWriter, wait time.Duration) {
	if isNilResponseWriter(w) {
		return
	}
	seconds := int(math.Ceil(wait.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
}

func applyRateLimit(w http.ResponseWriter, r *http.Request, next http.Handler, limiter Limiter, cost float64, onLimit func(http.ResponseWriter, *http.Request)) {
	if r == nil {
		return
	}

	cost = sanitizeCost(cost)

	if isNilLimiter(limiter) {
		if r != nil && !isNilResponseWriter(w) && !isNilAny(next) {
			next.ServeHTTP(w, r)
		}
		return
	}

	allowed := true
	var wait time.Duration

	if cost > 0 {
		if !limiter.AllowN(cost) {
			allowed = false
			_, wait = limiter.AllowWithDuration(cost)
		}
	}

	reportRateLimitLimit(w, limiter)
	if !isNilResponseWriter(w) {
		w.Header().Set("X-RateLimit-Remaining", formatCount(clampedAvailable(limiter)))
	}

	if !allowed {
		setRetryAfter(w, wait)
		if !isNilAny(onLimit) && r != nil && !isNilResponseWriter(w) {
			onLimit(w, r)
			return
		}
		if !isNilResponseWriter(w) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("Too Many Requests\n"))
		}
		return
	}

	if r != nil && !isNilResponseWriter(w) && !isNilAny(next) {
		next.ServeHTTP(w, r)
	}
}

func rateLimitMiddleware(limiter Limiter, condition func(*http.Request) bool, costExtractor func(*http.Request) float64, onLimit func(http.ResponseWriter, *http.Request)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isNilLimiter(limiter) {
				if r != nil && !isNilResponseWriter(w) && !isNilAny(next) {
					next.ServeHTTP(w, r)
				}
				return
			}

			if !isNilAny(condition) && r != nil && condition(r) {
				reportRateLimitLimit(w, limiter)
				if !isNilResponseWriter(w) {
					w.Header().Set("X-RateLimit-Remaining", formatCount(clampedAvailable(limiter)))
				}
				if r != nil && !isNilResponseWriter(w) && !isNilAny(next) {
					next.ServeHTTP(w, r)
				}
				return
			}

			cost := 1.0
			if !isNilAny(costExtractor) && r != nil {
				cost = sanitizeCost(costExtractor(r))
			}
			applyRateLimit(w, r, next, limiter, cost, onLimit)
		})
	}
}

func RateLimitMiddleware(limiter Limiter) func(http.Handler) http.Handler {
	return rateLimitMiddleware(limiter, nil, nil, nil)
}

func RateLimitMiddlewareWithCondition(limiter Limiter, condition func(*http.Request) bool, onLimit func(http.ResponseWriter, *http.Request)) func(http.Handler) http.Handler {
	return rateLimitMiddleware(limiter, condition, nil, onLimit)
}

func RateLimitMiddlewareWithHandler(limiter Limiter, onLimit func(http.ResponseWriter, *http.Request)) func(http.Handler) http.Handler {
	return rateLimitMiddleware(limiter, nil, nil, onLimit)
}

func RateLimitMiddlewareWithCost(limiter Limiter, costExtractor func(*http.Request) float64, onLimit func(http.ResponseWriter, *http.Request)) func(http.Handler) http.Handler {
	return rateLimitMiddleware(limiter, nil, costExtractor, onLimit)
}

func callBoolMethod(v reflect.Value, name string, args ...reflect.Value) (result bool, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			result = false
			ok = false
		}
	}()

	if !v.IsValid() {
		return false, false
	}
	m := v.MethodByName(name)
	if !m.IsValid() {
		return false, false
	}
	mt := m.Type()
	if mt.NumIn() != len(args) {
		return false, false
	}
	for i, arg := range args {
		if !arg.IsValid() || !arg.Type().AssignableTo(mt.In(i)) {
			return false, false
		}
	}
	outs := m.Call(args)
	if len(outs) != 1 || outs[0].Kind() != reflect.Bool {
		return false, false
	}
	return outs[0].Bool(), true
}

func callFloatMethod(v reflect.Value, name string, args ...reflect.Value) (result float64, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			result = 0
			ok = false
		}
	}()

	if !v.IsValid() {
		return 0, false
	}
	m := v.MethodByName(name)
	if !m.IsValid() {
		return 0, false
	}
	mt := m.Type()
	if mt.NumIn() != len(args) {
		return 0, false
	}
	for i, arg := range args {
		if !arg.IsValid() || !arg.Type().AssignableTo(mt.In(i)) {
			return 0, false
		}
	}
	outs := m.Call(args)
	if len(outs) != 1 {
		return 0, false
	}
	if outs[0].CanFloat() {
		return outs[0].Float(), true
	}
	switch outs[0].Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(outs[0].Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(outs[0].Uint()), true
	}
	return 0, false
}

func callDurationMethod(v reflect.Value, name string, args ...reflect.Value) (result time.Duration, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			result = 0
			ok = false
		}
	}()

	if !v.IsValid() {
		return 0, false
	}
	m := v.MethodByName(name)
	if !m.IsValid() {
		return 0, false
	}
	mt := m.Type()
	if mt.NumIn() != len(args) {
		return 0, false
	}
	for i, arg := range args {
		if !arg.IsValid() || !arg.Type().AssignableTo(mt.In(i)) {
			return 0, false
		}
	}
	outs := m.Call(args)
	for _, out := range outs {
		if out.Type() == reflect.TypeOf(time.Duration(0)) {
			return out.Interface().(time.Duration), true
		}
	}
	return 0, false
}

func callBoolDurationMethod(v reflect.Value, name string, args ...reflect.Value) (result bool, wait time.Duration, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			result = false
			wait = 0
			ok = false
		}
	}()

	if !v.IsValid() {
		return false, 0, false
	}
	m := v.MethodByName(name)
	if !m.IsValid() {
		return false, 0, false
	}
	mt := m.Type()
	if mt.NumIn() != len(args) {
		return false, 0, false
	}
	for i, arg := range args {
		if !arg.IsValid() || !arg.Type().AssignableTo(mt.In(i)) {
			return false, 0, false
		}
	}
	outs := m.Call(args)
	if len(outs) != 2 {
		return false, 0, false
	}
	foundBool := false
	foundDuration := false
	for _, out := range outs {
		if !foundBool && out.Kind() == reflect.Bool {
			result = out.Bool()
			foundBool = true
		} else if !foundDuration && out.Type() == reflect.TypeOf(time.Duration(0)) {
			wait = out.Interface().(time.Duration)
			foundDuration = true
		} else {
			return false, 0, false
		}
	}
	if !foundBool || !foundDuration {
		return false, 0, false
	}
	ok = true
	return result, wait, true
}

func callLimiterMethod(v reflect.Value, args []reflect.Value) (Limiter, bool) {
	defer func() {
		_ = recover()
	}()

	if !v.IsValid() {
		return nil, false
	}
	mt := v.Type()
	if mt.NumIn() != len(args) {
		return nil, false
	}
	for i, arg := range args {
		if !arg.IsValid() || !arg.Type().AssignableTo(mt.In(i)) {
			return nil, false
		}
	}
	outs := v.Call(args)
	if len(outs) != 1 {
		return nil, false
	}
	l, ok := outs[0].Interface().(Limiter)
	if !ok || isNilLimiter(l) {
		return nil, false
	}
	return l, true
}

func resolveKeyedLimiter(val any, key string) (result Limiter) {
	defer func() {
		if r := recover(); r != nil {
			result = nil
		}
	}()

	if isNilAny(val) {
		return nil
	}

	rv := reflect.ValueOf(val)
	rt := rv.Type()
	keyValue := reflect.ValueOf(key)
	for i := 0; i < rt.NumMethod(); i++ {
		m := rt.Method(i)
		if m.Type.NumIn() == 2 &&
			m.Type.In(1) == reflect.TypeOf("") &&
			m.Type.NumOut() == 1 &&
			m.Type.Out(0).Implements(limiterType) {
			if l, ok := callLimiterMethod(rv.Method(i), []reflect.Value{keyValue}); ok {
				return l
			}
		}
	}

	switch rv.Kind() {
	case reflect.Map:
		if rv.Type().Key() == reflect.TypeOf("") && rv.Type().Elem().Implements(limiterType) {
			mv := rv.MapIndex(keyValue)
			if mv.IsValid() {
				if l, ok := mv.Interface().(Limiter); ok && !isNilLimiter(l) {
					return l
				}
			}
		}
		return nil
	case reflect.Func:
		ft := rv.Type()
		if ft.NumIn() == 1 && ft.In(0) == reflect.TypeOf("") &&
			ft.NumOut() == 1 && ft.Out(0).Implements(limiterType) {
			if l, ok := callLimiterMethod(rv, []reflect.Value{keyValue}); ok {
				return l
			}
		}
		return nil
	}

	base := rv
	for base.Kind() == reflect.Interface || base.Kind() == reflect.Pointer {
		if base.IsNil() {
			return nil
		}
		base = base.Elem()
	}
	if base.Kind() != reflect.Struct {
		return nil
	}

	for i := 0; i < base.NumField(); i++ {
		f := base.Field(i)
		if !f.CanInterface() || f.Kind() != reflect.Map || f.IsNil() {
			continue
		}
		if f.Type().Key() != reflect.TypeOf("") || !f.Type().Elem().Implements(limiterType) {
			continue
		}
		mv := f.MapIndex(keyValue)
		if mv.IsValid() {
			if l, ok := mv.Interface().(Limiter); ok && !isNilLimiter(l) {
				return l
			}
		}
	}

	return nil
}

func keyedRateLimitMiddleware(kl any, keyExtractor func(*http.Request) string, costExtractor func(*http.Request) float64, onLimit func(http.ResponseWriter, *http.Request)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isNilAny(kl) {
				if r != nil && !isNilResponseWriter(w) && !isNilAny(next) {
					next.ServeHTTP(w, r)
				}
				return
			}

			if r == nil {
				return
			}

			key := ""
			if !isNilAny(keyExtractor) && r != nil {
				key = keyExtractor(r)
			}

			resolved := resolveKeyedLimiter(kl, key)
			if resolved != nil {
				cost := 1.0
				if !isNilAny(costExtractor) && r != nil {
					cost = sanitizeCost(costExtractor(r))
				}
				applyRateLimit(w, r, next, resolved, cost, onLimit)
				return
			}

			klValue := reflect.ValueOf(kl)
			cost := 1.0
			if !isNilAny(costExtractor) && r != nil {
				cost = sanitizeCost(costExtractor(r))
			}

			allowed := true
			var wait time.Duration
			if cost > 0 {
				if b, d, ok := callBoolDurationMethod(klValue, "AllowWithDuration", reflect.ValueOf(key), reflect.ValueOf(cost)); ok {
					allowed = b
					wait = d
				} else if ok, result := callBoolMethod(klValue, "AllowN", reflect.ValueOf(key), reflect.ValueOf(cost)); ok {
					allowed = result
					if !allowed {
						if d, ok := callDurationMethod(klValue, "AllowWithDuration", reflect.ValueOf(key), reflect.ValueOf(cost)); ok {
							wait = d
						} else if d, ok := callDurationMethod(klValue, "Reserve", reflect.ValueOf(key), reflect.ValueOf(cost)); ok {
							wait = d
						}
					}
				} else if cost == 1 {
					if ok, result := callBoolMethod(klValue, "Allow", reflect.ValueOf(key)); ok {
						allowed = result
						if !allowed {
							if d, ok := callDurationMethod(klValue, "AllowWithDuration", reflect.ValueOf(key), reflect.ValueOf(cost)); ok {
								wait = d
							} else if d, ok := callDurationMethod(klValue, "Reserve", reflect.ValueOf(key), reflect.ValueOf(cost)); ok {
								wait = d
							}
						}
					}
				}
			}

			remaining := 0.0
			remainingFound := false
			if v, ok := callFloatMethod(klValue, "Available", reflect.ValueOf(key)); ok && !(math.IsNaN(v) || math.IsInf(v, 0)) {
				remaining = v
				remainingFound = true
			}
			if !remainingFound {
				if v, ok := callFloatMethod(klValue, "Available"); ok && !(math.IsNaN(v) || math.IsInf(v, 0)) {
					remaining = v
					remainingFound = true
				}
			}
			if !remainingFound || remaining <= 0 {
				remaining = 0
			}

			capacity := 0.0
			capacityFound := false
			for _, name := range []string{"Capacity", "Limit", "Burst", "Max"} {
				if v, ok := callFloatMethod(klValue, name, reflect.ValueOf(key)); ok && !(math.IsNaN(v) || math.IsInf(v, 0)) {
					capacity = v
					capacityFound = true
					break
				}
			}
			if !capacityFound {
				for _, name := range []string{"Capacity", "Limit", "Burst", "Max"} {
					if v, ok := callFloatMethod(klValue, name); ok && !(math.IsNaN(v) || math.IsInf(v, 0)) {
						capacity = v
						capacityFound = true
						break
					}
				}
			}

			if !isNilResponseWriter(w) {
				w.Header().Set("X-RateLimit-Limit", formatCount(capacity))
				w.Header().Set("X-RateLimit-Remaining", formatCount(remaining))
			}

			if !allowed {
				setRetryAfter(w, wait)
				if !isNilAny(onLimit) && r != nil && !isNilResponseWriter(w) {
					onLimit(w, r)
					return
				}
				if !isNilResponseWriter(w) {
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = w.Write([]byte("Too Many Requests\n"))
				}
				return
			}

			if r != nil && !isNilResponseWriter(w) && !isNilAny(next) {
				next.ServeHTTP(w, r)
			}
		})
	}
}

func KeyedRateLimitMiddleware(kl any, keyExtractor func(*http.Request) string) func(http.Handler) http.Handler {
	return keyedRateLimitMiddleware(kl, keyExtractor, nil, nil)
}

func KeyedRateLimitMiddlewareWithCost(kl any, keyExtractor func(*http.Request) string, costExtractor func(*http.Request) float64, onLimit func(http.ResponseWriter, *http.Request)) func(http.Handler) http.Handler {
	return keyedRateLimitMiddleware(kl, keyExtractor, costExtractor, onLimit)
}

func KeyedRateLimitMiddlewareWithHandler(kl any, keyExtractor func(*http.Request) string, onLimit func(http.ResponseWriter, *http.Request)) func(http.Handler) http.Handler {
	return keyedRateLimitMiddleware(kl, keyExtractor, nil, onLimit)
}

// ClientIP extracts the host portion of r.RemoteAddr. It returns an empty
// string when r is nil or the address cannot be parsed.
func ClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		if r.RemoteAddr == "" {
			return ""
		}
		return r.RemoteAddr
	}
	return host
}

// IPRateLimitMiddleware returns middleware that applies a separate rate limiter
// to each client IP address. factory is used to create a limiter for each new IP.
func IPRateLimitMiddleware(factory func() Limiter) func(http.Handler) http.Handler {
	if factory == nil {
		return RateLimitMiddleware(nil)
	}
	kl := NewKeyedLimiter(factory)
	return KeyedRateLimitMiddleware(kl, func(r *http.Request) string {
		return ClientIP(r)
	})
}

// IPRateLimitMiddlewareWithHandler returns middleware that applies a separate
// rate limiter to each client IP address. factory creates a limiter for each new
// IP. onLimit is invoked when a request is rejected; when nil a default 429
// response is written.
func IPRateLimitMiddlewareWithHandler(factory func() Limiter, onLimit func(http.ResponseWriter, *http.Request)) func(http.Handler) http.Handler {
	if factory == nil {
		return RateLimitMiddlewareWithHandler(nil, onLimit)
	}
	kl := NewKeyedLimiter(factory)
	return KeyedRateLimitMiddlewareWithCost(kl, func(r *http.Request) string {
		return ClientIP(r)
	}, nil, onLimit)
}

// IPRateLimitMiddlewareWithCost returns middleware that applies a separate rate
// limiter to each client IP address. factory creates a limiter for each new IP
// and costExtractor determines the token cost of each request. onLimit may be
// nil, in which case a default 429 response is written.
func IPRateLimitMiddlewareWithCost(factory func() Limiter, costExtractor func(*http.Request) float64, onLimit func(http.ResponseWriter, *http.Request)) func(http.Handler) http.Handler {
	if factory == nil {
		return RateLimitMiddlewareWithCost(nil, costExtractor, onLimit)
	}
	kl := NewKeyedLimiter(factory)
	return KeyedRateLimitMiddlewareWithCost(kl, func(r *http.Request) string {
		return ClientIP(r)
	}, costExtractor, onLimit)
}
