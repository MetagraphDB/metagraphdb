package graphid

import (
	"reflect"
	"testing"
)

func TestGraphID_Marshall(t *testing.T) {
	type fields struct {
		EntityType EntityType
		EntityId   EntityId
		MachineId  MachineId
	}
	tests := []struct {
		name   string
		fields fields
		want   uint64
	}{
		{
			name: "BasePositive_Node",
			fields: fields{
				EntityType: ENTITY_TYPE_NODE,
				EntityId:   0b00000000000100100101101101000100,
				MachineId:  1,
			},
			want: 0b1_00000000000100100101101101000100_00000001,
		},
		{
			name: "BasePositive_Edge",
			fields: fields{
				EntityType: ENTITY_TYPE_EDGE,
				EntityId:   0b00000000000100100101101101000100,
				MachineId:  1,
			},
			want: 0b10_00000000000100100101101101000100_00000001,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gid := GraphID{
				EntityType: tt.fields.EntityType,
				EntityId:   tt.fields.EntityId,
				MachineId:  tt.fields.MachineId,
			}
			if got := gid.Marshall(); got != tt.want {
				t.Errorf("GraphID.Marshall() = %b, want %b", got, tt.want)
			}
		})
	}
}

func TestUnmarshall(t *testing.T) {
	type args struct {
		gidUint64 uint64
	}
	tests := []struct {
		name    string
		args    args
		want    GraphID
		wantErr bool
	}{
		{
			name: "BasePositive",
			args: args{
				gidUint64: 0b1_00000000000100100101101101000100_00000001,
			},
			want: GraphID{
				EntityType: ENTITY_TYPE_NODE,
				EntityId:   0b00000000000100100101101101000100,
				MachineId:  1,
			},
			wantErr: false,
		},
		{
			name: "BaseNegative",
			args: args{
				gidUint64: 0,
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Unmarshall(tt.args.gidUint64)
			if (err != nil) != tt.wantErr {
				t.Errorf("Unmarshall() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Unmarshall() = %v, want %v", got, tt.want)
			}
		})
	}
}
