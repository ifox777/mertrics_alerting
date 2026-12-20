package middleware

import (
	"bytes"
	"crypto/hmac"
	"io"
	"log"
	"net/http"

	"github.com/ifox777/metrics-alerting/internal/signature"
)

type bufferedResponseWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (bw *bufferedResponseWriter) Header() http.Header {
	return bw.header
}

func (bw *bufferedResponseWriter) WriteHeader(statusCode int) {
	if bw.status == 0 {
		bw.status = statusCode
	}
}

func (bw *bufferedResponseWriter) Write(data []byte) (int, error) {
	bw.WriteHeader(http.StatusOK)
	n, err := (*bytes.Buffer).Write(&bw.body, data)
	if err != nil {
		log.Printf("write body: %v", err)

		return 0, err
	}
	return n, nil
}

func SignResponse(key string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if key != "" {
				buffer := bufferedResponseWriter{
					header: make(http.Header),
				}
				next.ServeHTTP(&buffer, r)
				body := buffer.body.Bytes()

				hash := signature.Sign(body, key)

				buffer.Header().Set("HashSHA256", hash)

				for name, values := range buffer.Header() {
					w.Header()[name] = values
				}

				buffer.WriteHeader(http.StatusOK)
				w.WriteHeader(buffer.status)
				if _, err := w.Write(body); err != nil {
					log.Printf("write response: %v", err)
				}

				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func VerifyRequest(key string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if key != "" {
				hash := r.Header.Get("HashSHA256")
				requestBody, err := io.ReadAll(r.Body)
				if err != nil {
					log.Printf("read metric: %v", err)
					writeEncodingError(w, http.StatusBadRequest, "read body error")
					return
				}

				serverHash := signature.Sign(requestBody, key)
				isEqual := hmac.Equal([]byte(hash), []byte(serverHash))

				if !isEqual {
					log.Printf("read metric: %v", isEqual)
					writeEncodingError(w, http.StatusBadRequest, "key equal error")
					return
				}
				reader := bytes.NewReader(requestBody)
				body := io.NopCloser(reader)

				r.Body = body

			}
			next.ServeHTTP(w, r)
		})
	}
}
