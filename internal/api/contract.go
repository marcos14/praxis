package api

import (
	"fmt"
	"net/http"

	"github.com/marcos14/praxis/internal/core"
)

// answerContract answers the contract of the analysis of a demand (decision 99): some questions, all of
// them, or, with all_recommended, the recommended answer of each question left. With every question
// answered the demand goes on; otherwise it keeps waiting, with the answers recorded.
func (s *Server) answerContract(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AllRecommended bool                  `json:"all_recommended"`
		Answers        []core.ContractAnswer `json:"answers"`
	}
	if !decode(w, r, &in) {
		return
	}
	var d core.Demand
	err := s.decideAround(r, core.ActApproveProposal, func() (err error) {
		d, err = s.Engine.AnswerContract(r.PathValue("id"), in.Answers, in.AllRecommended, who(r).Name)
		return err
	})
	proposalResult(w, d, err)
}

// contractBrief is what the card of a demand that waits for its contract says it waits for.
func contractBrief(d core.Demand) string {
	left := len(d.Contract.Unanswered())
	s := fmt.Sprintf("A análise espera as respostas do contrato: %d de %d pergunta(s) sem resposta, com as recomendadas marcadas. Responda tudo de uma vez (ou mantenha as recomendadas); depois disso a demanda segue sem perguntar de novo.", left, len(d.Contract.Questions))
	if d.Contract.Waiting != "" {
		s += " Fora desta tela, ela também esperou " + d.Contract.Waiting + "."
	}
	return s
}
