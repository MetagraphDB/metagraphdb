package graphid

import (
	"strconv"
	"strings"
)

// Parse читает канонический текстовый GraphID.
func Parse(text string) (GraphID, error) {
	kind, parts, ok := strings.Cut(text, "-")
	if !ok {
		return GraphID{}, ErrGIDParsing_LengthError
	}
	entityText, machineText, ok := strings.Cut(parts, ":")
	if !ok {
		return GraphID{}, ErrGIDParsing_LengthError
	}
	var entityType EntityType
	for candidate, name := range EntityTypeToString {
		if kind == name {
			entityType = candidate
			break
		}
	}
	if entityType == 0 {
		return GraphID{}, ErrGIDParsing_IncorrectEntityType
	}
	entityID, err := strconv.ParseUint(entityText, 10, int(EntityIdLengthBits))
	if err != nil || entityID < uint64(MinEntityId) || entityID >= uint64(MaxEntityId) ||
		strconv.FormatUint(entityID, 10) != entityText {
		return GraphID{}, ErrGIDParsing_IncorrectEntityId
	}
	machineID, err := strconv.ParseUint(machineText, 10, int(MachineIdLengthBits))
	if err != nil || machineID < uint64(MinMachineID) || machineID >= uint64(MaxMachineID) ||
		strconv.FormatUint(machineID, 10) != machineText {
		return GraphID{}, ErrGIDParsing_IncorrectMachineId
	}
	return GraphID{EntityType: entityType, EntityId: EntityId(entityID), MachineId: MachineId(machineID)}, nil
}
