package api

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/sirosfoundation/go-zk-circuits/pkg/sigalg"
)

// AlgorithmsHandler serves GET/HEAD /v1/algorithms.json: the signature
// algorithm vocabulary that a catalog entry's issuerAlg and deviceAlg are
// drawn from (pkg/sigalg/algorithms.json, docs/algorithms.md). The bytes are
// the embedded file as committed, so consumers in other languages read the
// same data the service validates against.
// @Summary Signature algorithm vocabulary for issuerAlg/deviceAlg
// @Tags Manifest
// @Produce json
// @Success 200 {object} sigalg.Vocabulary
// @Success 304
// @Router /v1/algorithms.json [get]
func AlgorithmsHandler() gin.HandlerFunc {
	body := sigalg.VocabularyJSON()
	etag := weakETag(body)
	return func(c *gin.Context) {
		serveJSONWithCaching(c, body, etag, "public, max-age=3600", time.Time{})
	}
}
