package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/minio/madmin-go/v3"
	"github.com/minio/minio-go/v7"
)

// fail translates a MinIO SDK error into a JSON error response.
func fail(w http.ResponseWriter, err error) {
	status, msg := classify(err)
	writeError(w, status, msg)
}

func classify(err error) (int, string) {
	if errors.Is(err, context.DeadlineExceeded) {
		return http.StatusGatewayTimeout, "MinIO did not respond in time"
	}
	var aerr madmin.ErrorResponse
	if errors.As(err, &aerr) && aerr.Code != "" {
		return statusForCode(aerr.Code, http.StatusBadRequest), friendly(aerr.Code, aerr.Message)
	}
	if merr := minio.ToErrorResponse(err); merr.Code != "" {
		st := merr.StatusCode
		if st == 0 {
			st = statusForCode(merr.Code, http.StatusBadRequest)
		}
		return st, friendly(merr.Code, merr.Message)
	}
	msg := err.Error()
	if strings.Contains(msg, "connection refused") || strings.Contains(msg, "no such host") || strings.Contains(msg, "certificate") {
		return http.StatusBadGateway, "cannot reach MinIO: " + msg
	}
	return http.StatusBadRequest, msg
}

func statusForCode(code string, def int) int {
	switch {
	case code == "AccessDenied" || strings.HasPrefix(code, "XMinioAdminNotAuthorized"):
		return http.StatusForbidden
	case code == "InvalidAccessKeyId" || code == "SignatureDoesNotMatch" || code == "XMinioInvalidAccessKey":
		// Not 401: that status means "app session expired" to the web UI.
		return http.StatusBadGateway
	case strings.Contains(code, "NoSuch") || strings.HasSuffix(code, "NotFound"):
		return http.StatusNotFound
	case strings.Contains(code, "AlreadyExists") || strings.Contains(code, "AlreadyOwned") || code == "BucketNotEmpty":
		return http.StatusConflict
	}
	return def
}

func friendly(code, msg string) string {
	switch code {
	case "InvalidAccessKeyId", "XMinioInvalidAccessKey":
		return "MinIO does not know this access key. Check the server's saved credentials."
	case "SignatureDoesNotMatch":
		return "MinIO rejected the secret key. Check the server's saved credentials."
	}
	if code == "AccessDenied" {
		return "Access denied: your account lacks permission for this action."
	}
	if msg == "" {
		return code
	}
	return msg
}
