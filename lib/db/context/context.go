package context

type ContextKey string

var TxIdKey ContextKey = ContextKey("_txId")
var TxKey ContextKey = ContextKey("_txObject")
