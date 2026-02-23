package grpc

import (
	"context"
	"encoding/json"
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	annotationV0 "github.com/grafana/grafana/apps/annotation/pkg/apis/annotation/v0alpha1"
	"github.com/grafana/grafana/pkg/registry/apps/annotation"
	storev1 "github.com/grafana/grafana/pkg/registry/apps/annotation/storepb/v1"
)

// storeGRPC provides a gRPC client implementation of the annotation.Store,
// annotation.LifecycleManager, and annotation.TagProvider interfaces
type storeGRPC struct {
	client storev1.AnnotationStoreClient
}

var _ annotation.Store = (*storeGRPC)(nil)
var _ annotation.LifecycleManager = (*storeGRPC)(nil)
var _ annotation.TagProvider = (*storeGRPC)(nil)

// NewStoreGRPC creates a new gRPC-based annotation store client
func NewStoreGRPC(conn grpc.ClientConnInterface) annotation.Store {
	return &storeGRPC{
		client: storev1.NewAnnotationStoreClient(conn),
	}
}

func (s *storeGRPC) Get(ctx context.Context, namespace, name string) (*annotationV0.Annotation, error) {
	req := &storev1.GetRequest{
		Namespace: namespace,
		Name:      name,
	}

	resp, err := s.client.Get(ctx, req)
	if err != nil {
		return nil, mapGRPCError(err)
	}

	var anno annotationV0.Annotation
	if err := json.Unmarshal(resp.Annotation, &anno); err != nil {
		return nil, fmt.Errorf("failed to unmarshal annotation: %w", err)
	}

	return &anno, nil
}

func (s *storeGRPC) List(ctx context.Context, namespace string, opts annotation.ListOptions) (*annotation.AnnotationList, error) {
	req := &storev1.ListRequest{
		Namespace: namespace,
		Options:   toProtoListOptions(opts),
	}

	resp, err := s.client.List(ctx, req)
	if err != nil {
		return nil, mapGRPCError(err)
	}

	items := make([]annotationV0.Annotation, 0, len(resp.Items))
	for i, itemBytes := range resp.Items {
		var anno annotationV0.Annotation
		if err := json.Unmarshal(itemBytes, &anno); err != nil {
			return nil, fmt.Errorf("failed to unmarshal annotation at index %d: %w", i, err)
		}
		items = append(items, anno)
	}

	return &annotation.AnnotationList{
		Items:    items,
		Continue: resp.Continue,
	}, nil
}

func (s *storeGRPC) Create(ctx context.Context, anno *annotationV0.Annotation) (*annotationV0.Annotation, error) {
	annoBytes, err := json.Marshal(anno)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal annotation: %w", err)
	}

	req := &storev1.CreateRequest{
		Annotation: annoBytes,
	}

	resp, err := s.client.Create(ctx, req)
	if err != nil {
		return nil, mapGRPCError(err)
	}

	var createdAnno annotationV0.Annotation
	if err := json.Unmarshal(resp.Annotation, &createdAnno); err != nil {
		return nil, fmt.Errorf("failed to unmarshal created annotation: %w", err)
	}

	return &createdAnno, nil
}

func (s *storeGRPC) Update(ctx context.Context, anno *annotationV0.Annotation) (*annotationV0.Annotation, error) {
	annoBytes, err := json.Marshal(anno)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal annotation: %w", err)
	}

	req := &storev1.UpdateRequest{
		Annotation: annoBytes,
	}

	resp, err := s.client.Update(ctx, req)
	if err != nil {
		return nil, mapGRPCError(err)
	}

	var updatedAnno annotationV0.Annotation
	if err := json.Unmarshal(resp.Annotation, &updatedAnno); err != nil {
		return nil, fmt.Errorf("failed to unmarshal updated annotation: %w", err)
	}

	return &updatedAnno, nil
}

func (s *storeGRPC) Delete(ctx context.Context, namespace, name string) error {
	req := &storev1.DeleteRequest{
		Namespace: namespace,
		Name:      name,
	}

	_, err := s.client.Delete(ctx, req)
	if err != nil {
		return mapGRPCError(err)
	}

	return nil
}

func (s *storeGRPC) Cleanup(ctx context.Context) (int64, error) {
	req := &storev1.CleanupRequest{}

	resp, err := s.client.Cleanup(ctx, req)
	if err != nil {
		return 0, mapGRPCError(err)
	}

	return resp.DeletedCount, nil
}

func (s *storeGRPC) ListTags(ctx context.Context, namespace string, opts annotation.TagListOptions) ([]annotation.Tag, error) {
	req := &storev1.ListTagsRequest{
		Namespace: namespace,
		Options:   toProtoTagListOptions(opts),
	}

	resp, err := s.client.ListTags(ctx, req)
	if err != nil {
		return nil, mapGRPCError(err)
	}

	tags := make([]annotation.Tag, 0, len(resp.Tags))
	for _, protoTag := range resp.Tags {
		tags = append(tags, annotation.Tag{
			Name:  protoTag.Name,
			Count: protoTag.Count,
		})
	}

	return tags, nil
}

// toProtoListOptions converts annotation.ListOptions to proto ListOptions
func toProtoListOptions(opts annotation.ListOptions) *storev1.ListOptions {
	return &storev1.ListOptions{
		DashboardUid:   opts.DashboardUID,
		PanelId:        opts.PanelID,
		From:           opts.From,
		To:             opts.To,
		Limit:          opts.Limit,
		Continue:       opts.Continue,
		Tags:           opts.Tags,
		TagsMatchAny:   opts.TagsMatchAny,
		Scopes:         opts.Scopes,
		ScopesMatchAny: opts.ScopesMatchAny,
	}
}

// toProtoTagListOptions converts annotation.TagListOptions to proto TagListOptions
func toProtoTagListOptions(opts annotation.TagListOptions) *storev1.TagListOptions {
	return &storev1.TagListOptions{
		Prefix: opts.Prefix,
		Limit:  int32(opts.Limit),
	}
}

// mapGRPCError maps gRPC errors to appropriate application errors
func mapGRPCError(err error) error {
	if err == nil {
		return nil
	}

	st, ok := status.FromError(err)
	if !ok {
		return err
	}

	switch st.Code() {
	case codes.NotFound:
		return fmt.Errorf("annotation not found")
	case codes.AlreadyExists:
		return fmt.Errorf("annotation already exists")
	case codes.InvalidArgument:
		return fmt.Errorf("invalid argument: %s", st.Message())
	default:
		return fmt.Errorf("grpc error: %s", st.Message())
	}
}
