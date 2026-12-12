package response

import (
	"encoding/json"
	"net/http"
	"time"
)

type R struct {
	Code int         `json:"code"`
	Msg  string      `json:"msg"`
	TS   int64       `json:"ts"`
	Data interface{} `json:"data,omitempty"`
}

func OK(data interface{}) R {
	return R{
		Code: 0,
		Msg:  "操作成功",
		TS:   time.Now().UnixMilli(),
		Data: data,
	}
}

func OKEmpty() R {
	return R{
		Code: 0,
		Msg:  "操作成功",
		TS:   time.Now().UnixMilli(),
	}
}

func Err(code int, msg string) R {
	return R{
		Code: code,
		Msg:  msg,
		TS:   time.Now().UnixMilli(),
	}
}

func ErrDefault(msg string) R {
	return Err(-1, msg)
}

// HTTPStatus maps an envelope to the HTTP status it is sent with.
//
// Business errors keep HTTP 200 with the code inside the body, as the
// frontend has always expected. Authentication and authorization failures
// are the exception: they are also reported as real HTTP 401 / 403 so that
// plain HTTP clients notice them. Before this, `curl -f` happily saved a
// {"code":401,...} body as install.sh and bash tried to execute it.
func HTTPStatus(payload R) int {
	switch payload.Code {
	case http.StatusUnauthorized:
		return http.StatusUnauthorized
	case http.StatusForbidden:
		return http.StatusForbidden
	default:
		return http.StatusOK
	}
}

func WriteJSON(w http.ResponseWriter, payload R) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if status := HTTPStatus(payload); status != http.StatusOK {
		w.WriteHeader(status)
	}
	_ = json.NewEncoder(w).Encode(payload)
}
