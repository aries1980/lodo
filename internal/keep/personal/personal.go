// Package personal is the keep-personal backend: the mobile Google Keep
// sync transport for personal @gmail.com accounts, which the official
// Keep API rejects. It speaks the same private changes API as gkeepapi,
// authenticated with an account email and a master token minted through
// Google's browser flow.
//
// The mapping is the shared checklist-item-per-task model in the parent
// keep package: one note is one page, one checklist item is one block,
// unchecked is TODO and checked is DONE. The Time Maps note is a text note
// parsed back into an outline tree.
package personal
