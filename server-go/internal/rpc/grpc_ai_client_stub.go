//go:build !grpcproto

package rpc

import "context"

// GRPCAIClient is a cross-platform placeholder when built without `-tags grpcproto`.
type GRPCAIClient struct {
	target string
}

// NewGRPCAIClient returns a placeholder GRPCAIClient pointing at target.
func NewGRPCAIClient(target string) *GRPCAIClient {
	return &GRPCAIClient{target: target}
}

// DialGRPCAIClient returns errGRPCProtoDisabled when proto stubs are not enabled.
func DialGRPCAIClient(target string) (*GRPCAIClient, error) {
	_ = target
	return nil, errGRPCProtoDisabled
}

// Target returns the configured gRPC address of the AI service.
func (c *GRPCAIClient) Target() string {
	return c.target
}

// ComputeAIMove returns errGRPCProtoDisabled when built without `-tags grpcproto`.
func (c *GRPCAIClient) ComputeAIMove(ctx context.Context, req AIMoveRequest) (*AIMoveResult, error) {
	_, _ = ctx, req
	return nil, errGRPCProtoDisabled
}

// Close is a no-op for the placeholder client.
func (c *GRPCAIClient) Close() error {
	return nil
}
