package tests

import (
	"context"
	"metagraph-db/internal/testsupport"
	pb "metagraph-db/internal/testsupport/pb"
	"reflect"
	"testing"
)

func TestMetaDBService_SetAttributeString(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	node, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node: %v", err)
	}

	type args struct {
		ctx      context.Context
		entityId uint64
		name     string
		value    string
	}
	tests := []struct {
		name    string
		args    args
		want    *pb.Attribute
		wantErr bool
	}{
		{
			name: "Successful Attribute Creation",
			args: args{
				ctx:      context.Background(),
				entityId: node.EntityId,
				name:     "test attribute",
				value:    "test value",
			},
			want: &pb.Attribute{
				Attribute: &pb.Attribute_StringAttribute{
					StringAttribute: &pb.StringAttribute{
						EntityId: node.EntityId,
						Name:     "test attribute",
						Value:    "test value",
						Type:     pb.AttributeType_STRING,
					},
				},
			},
			wantErr: false,
		},
		{
			name: "Failed Attribute Creation with Invalid Node ID",
			args: args{
				ctx:      context.Background(),
				entityId: 0, // Invalid Node ID
				name:     "test attribute",
				value:    "test value",
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attr, err := m.SetAttributeString(tt.args.ctx, &pb.SetAttrString{
				EntityId: tt.args.entityId,
				Name:     tt.args.name,
				Value:    tt.args.value,
			})
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.SetAttributeString() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && !reflect.DeepEqual(attr, tt.want) {
				t.Errorf("MetaDBService.SetAttributeString() got = %v, want %v", attr, tt.want)
			}
		})
	}
}

func TestMetaDBService_SetAttributeInt64(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	node, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node: %v", err)
	}

	type args struct {
		ctx      context.Context
		entityId uint64
		name     string
		value    int64
	}
	tests := []struct {
		name    string
		args    args
		want    *pb.Attribute
		wantErr bool
	}{
		{
			name: "Successful Attribute Creation",
			args: args{
				ctx:      context.Background(),
				entityId: node.EntityId,
				name:     "test attribute",
				value:    123456789,
			},
			want: &pb.Attribute{
				Attribute: &pb.Attribute_Int64Attribute{
					Int64Attribute: &pb.Int64Attribute{
						EntityId: node.EntityId,
						Name:     "test attribute",
						Value:    123456789,
						Type:     pb.AttributeType_INT,
					},
				},
			},
			wantErr: false,
		},
		{
			name: "Failed Attribute Creation with Invalid Node ID",
			args: args{
				ctx:      context.Background(),
				entityId: 0, // Invalid Node ID
				name:     "test attribute",
				value:    123456789,
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attr, err := m.SetAttributeInt64(tt.args.ctx, &pb.SetAttrInt64{
				EntityId: tt.args.entityId,
				Name:     tt.args.name,
				Value:    tt.args.value,
			})
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.SetAttributeInt64() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && !reflect.DeepEqual(attr, tt.want) {
				t.Errorf("MetaDBService.SetAttributeInt64() got = %v, want %v", attr, tt.want)
			}
		})
	}
}

func TestMetaDBService_GetAllAttributes(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	node, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node: %v", err)
	}

	_, err = m.SetAttributeString(context.Background(), &pb.SetAttrString{
		EntityId: node.EntityId,
		Name:     "test attribute",
		Value:    "test value",
	})
	if err != nil {
		t.Fatalf("Failed to set attribute: %v", err)
	}

	_, err = m.SetAttributeInt64(context.Background(), &pb.SetAttrInt64{
		EntityId: node.EntityId,
		Name:     "test attribute int",
		Value:    123456789,
	})
	if err != nil {
		t.Fatalf("Failed to set attribute: %v", err)
	}

	tests := []struct {
		name     string
		entityId uint64
		want     []*pb.Attribute
		wantErr  bool
	}{
		{
			name:     "Successful Get All Attributes",
			entityId: node.EntityId,
			want: []*pb.Attribute{
				{
					Attribute: &pb.Attribute_StringAttribute{
						StringAttribute: &pb.StringAttribute{
							EntityId: node.EntityId,
							Name:     "test attribute",
							Value:    "test value",
							Type:     pb.AttributeType_STRING,
						},
					},
				},
				{
					Attribute: &pb.Attribute_Int64Attribute{
						Int64Attribute: &pb.Int64Attribute{
							EntityId: node.EntityId,
							Name:     "test attribute int",
							Value:    123456789,
							Type:     pb.AttributeType_INT,
						},
					},
				},
			},
			wantErr: false,
		},
		{
			name:     "Failed Get All Attributes with Invalid Node ID",
			entityId: 0, // Invalid Node ID
			want:     []*pb.Attribute{},
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := m.GetAllAttributes(context.Background(), &pb.GraphId{
				EntityId: tt.entityId,
			})
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.GetAllAttributes() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && !reflect.DeepEqual(resp.Attributes, tt.want) {
				t.Errorf("MetaDBService.GetAllAttributes() got = %v, want %v", resp.Attributes, tt.want)
			}
		})
	}
}

func TestMetaDBService_GetAttributeByName(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	node, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node: %v", err)
	}

	_, err = m.SetAttributeString(context.Background(), &pb.SetAttrString{
		EntityId: node.EntityId,
		Name:     "test attribute",
		Value:    "test value",
	})
	if err != nil {
		t.Fatalf("Failed to set attribute: %v", err)
	}

	tests := []struct {
		name          string
		entityId      uint64
		attributeName string
		want          *pb.Attribute
		wantErr       bool
	}{
		{
			name:          "Successful Get Attribute By Name",
			entityId:      node.EntityId,
			attributeName: "test attribute",
			want: &pb.Attribute{
				Attribute: &pb.Attribute_StringAttribute{
					StringAttribute: &pb.StringAttribute{
						EntityId: node.EntityId,
						Name:     "test attribute",
						Value:    "test value",
						Type:     pb.AttributeType_STRING,
					},
				},
			},
			wantErr: false,
		},
		{
			name:          "Failed Get Attribute By Name with Invalid Node ID",
			entityId:      0, // Invalid Node ID
			attributeName: "test attribute",
			want:          nil,
			wantErr:       true,
		},
		{
			name:          "Failed Get Attribute By Name with Invalid Attribute Name",
			entityId:      node.EntityId,
			attributeName: "invalid attribute",
			want:          nil,
			wantErr:       true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := m.GetAttributeByName(context.Background(), &pb.GetAttributeByNameRequest{
				EntityId: tt.entityId,
				Name:     tt.attributeName,
			})
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.GetAttributeByName() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && !reflect.DeepEqual(resp, tt.want) {
				t.Errorf("MetaDBService.GetAttributeByName() got = %v, want %v", resp, tt.want)
			}
		})
	}
}

func TestMetaDBService_DeleteAttribute(t *testing.T) {
	m := &testsupport.CommandFixture{
		Mdb: newTestMetagraphDB(t),
	}

	defer func() {
		recover()
		m.Mdb.Close()
	}()

	node, err := m.CreateNode(context.Background(), &pb.CreateNodeRequest{})
	if err != nil {
		t.Fatalf("Failed to create node: %v", err)
	}

	_, err = m.SetAttributeString(context.Background(), &pb.SetAttrString{
		EntityId: node.EntityId,
		Name:     "test attribute",
		Value:    "test value",
	})
	if err != nil {
		t.Fatalf("Failed to set attribute: %v", err)
	}

	_, err = m.SetAttributeString(context.Background(), &pb.SetAttrString{
		EntityId: node.EntityId,
		Name:     "fixed attribute",
		Value:    "test value",
	})
	if err != nil {
		t.Fatalf("Failed to set attribute: %v", err)
	}

	tests := []struct {
		name          string
		entityId      uint64
		attributeName string
		wantErr       bool
	}{
		{
			name:          "Successful Delete Attribute",
			entityId:      node.EntityId,
			attributeName: "test attribute",
			wantErr:       false,
		},
		{
			name:          "Failed Delete Attribute with Invalid Node ID",
			entityId:      0, // Invalid Node ID
			attributeName: "test attribute",
			wantErr:       true,
		},
		{
			name:          "Delete Missing Attribute",
			entityId:      node.EntityId,
			attributeName: "missing attribute",
		},
		{
			name:          "Repeat Delete Attribute",
			entityId:      node.EntityId,
			attributeName: "test attribute",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			response, err := m.DeleteAttribute(context.Background(), &pb.DeleteAttributeRequest{
				EntityId: tt.entityId,
				Name:     tt.attributeName,
			})
			if (err != nil) != tt.wantErr {
				t.Errorf("MetaDBService.DeleteAttribute() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			if !tt.wantErr {
				if !response.GetOk() {
					t.Fatal("successful DeleteAttribute returned ok=false")
				}
				// Verify that after deletion, GetAllAttributes returns only "fixed attribute"
				resp, err := m.GetAllAttributes(context.Background(), &pb.GraphId{
					EntityId: node.EntityId,
				})
				if err != nil {
					t.Fatalf("Failed to get all attributes: %v", err)
				}

				if len(resp.Attributes) != 1 {
					t.Errorf("MetaDBService.GetAllAttributes() returned %d attributes, want 1", len(resp.Attributes))
				}

				expectedAttribute := &pb.Attribute{
					Attribute: &pb.Attribute_StringAttribute{
						StringAttribute: &pb.StringAttribute{
							EntityId: node.EntityId,
							Name:     "fixed attribute",
							Value:    "test value",
							Type:     pb.AttributeType_STRING,
						},
					},
				}

				if !reflect.DeepEqual(resp.Attributes[0], expectedAttribute) {
					t.Errorf("MetaDBService.GetAllAttributes() got unexpected attribute: %v, want %v", resp.Attributes[0], expectedAttribute)
				}
			}
		})
	}

}
