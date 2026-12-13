package store

import "github.com/marcos14/praxis/internal/core"

// Reads of the documents of the recurring causes, the proposals of a change of the registration, the
// queue of the derived events and the deadlines of the waits for a person (core/registry.go,
// core/reevaluation.go, core/waitdeadline.go): by the fields the controller looks them up by.

// ProductDemands are the demands of the product, by id.
func (s *Store) ProductDemands(productID string) ([]core.Demand, error) {
	return documentsWhere[core.Demand](s, "demand", "", "product_id", productID)
}

// RecurringCauses are the recurring causes of a product (empty: of every product), the oldest first.
func (s *Store) RecurringCauses(productID string) ([]core.RecurringCause, error) {
	if productID == "" {
		return documentsWhere[core.RecurringCause](s, core.RecurringKind, "created_at")
	}
	return documentsWhere[core.RecurringCause](s, core.RecurringKind, "created_at", "product_id", productID)
}

// RegistryProposals are the proposals of a product (empty: of every product) in status (empty: any),
// the oldest first.
func (s *Store) RegistryProposals(productID, status string) ([]core.RegistryProposal, error) {
	pairs := []string{}
	if productID != "" {
		pairs = append(pairs, "product_id", productID)
	}
	if status != "" {
		pairs = append(pairs, "status", status)
	}
	return documentsWhere[core.RegistryProposal](s, core.RegistryProposalKind, "created_at", pairs...)
}

// Reevaluations are the derived events in status (empty: any), the oldest first.
func (s *Store) Reevaluations(status string) ([]core.Reevaluation, error) {
	if status == "" {
		return documentsWhere[core.Reevaluation](s, core.ReevaluationKind, "created_at")
	}
	return documentsWhere[core.Reevaluation](s, core.ReevaluationKind, "created_at", "status", status)
}

// WaitDeadlines are the deadlines of the waits for a person in status (empty: any), by the moment
// each one is due next.
func (s *Store) WaitDeadlines(status string) ([]core.WaitDeadline, error) {
	if status == "" {
		return documentsWhere[core.WaitDeadline](s, core.WaitDeadlineKind, "next_at")
	}
	return documentsWhere[core.WaitDeadline](s, core.WaitDeadlineKind, "next_at", "status", status)
}
