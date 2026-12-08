//go:build bindings

package main

// generatingBindings is true when the Wails CLI builds shard only to read its
// bound methods; that run must not defer to an already running shard.
const generatingBindings = true
