package siteconnectionhttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/dujiao-next/internal/modules/siteconnection/application/redemption"
	contract "github.com/dujiao-next/internal/modules/siteconnection/contract"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

func secretInput(c *gin.Context, dst any) bool {
	c.Header("Cache-Control", "no-store")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if c.ContentType() != "application/json" || dec.Decode(dst) != nil || dec.Decode(new(json.RawMessage)) != io.EOF {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return false
	}
	return true
}

func supplierResult(c *gin.Context, val any, err error) {
	if err == nil {
		response.Success(c, val)
		return
	}
	if errors.Is(err, contract.ErrInvalid) {
		ginutil.RespondError(c, response.CodeBadRequest, "error.connection_invalid", nil)
		return
	}
	if errors.Is(err, contract.ErrNotFound) {
		ginutil.RespondError(c, response.CodeNotFound, "error.connection_not_found", nil)
		return
	}
	ginutil.RespondError(c, response.CodeInternal, "error.connection_fetch_failed", nil)
}

func (h *AdminHandler) RedeemHHYY(c *gin.Context) {
	actor, ok := ginutil.GetAdminID(c)
	if !ok {
		return
	}
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req redemption.OperatorRedemption
	if !secretInput(c, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
	defer cancel()
	result, err := h.connections.RedeemHHYY(ctx, id, actor, req)
	supplierResult(c, result, err)
}

func (h *AdminHandler) LookupHHYYReceipt(c *gin.Context) {
	if _, ok := ginutil.GetAdminID(c); !ok {
		return
	}
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req struct {
		Card string `json:"cdk"`
	}
	if !secretInput(c, &req) {
		return
	}
	result, err := h.connections.LookupHHYYReceipt(c.Request.Context(), id, req.Card)
	supplierResult(c, result, err)
}
