package utils

import "sort"

func SortUint64InPlace(arr *[]uint64) {
	sort.Slice(*arr, func(i, j int) bool {
		return (*arr)[i] < (*arr)[j]
	})
}
