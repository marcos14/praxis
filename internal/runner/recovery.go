package runner

// TimeoutResumeSection is the note of the entry that the controller queued again, by itself, after the
// time limit of the stage (decision 100): it continues from where the previous entry stopped, once.
func TimeoutResumeSection() string {
	return "\n\nRETOMADA DEPOIS DO LIMITE DE TEMPO\nA entrada anterior desta etapa, neste ciclo, terminou pelo limite de tempo, e o controlador a abriu de novo uma vez, sozinho: continue de onde ela parou. O parecer parcial dela, quando houve, é a entrada mais recente desta etapa no histórico, e as notas de andamento dela estão na pasta de PRAXIS_PROGRESS. Não refaça o que ela já comprovou, a não ser que o código tenha mudado; confira o estado real antes de seguir, priorize o que falta para o parecer e entregue dentro do tempo. Se esta entrada também esgotar o tempo, a demanda para e uma pessoa decide se amplia o limite.\n"
}
