#!/usr/bin/env bash
# Desliga uma instância aberta com abrir-imagem.sh e grava o disco dela como uma imagem
# pronta nova: disco único e compactado, que não depende da imagem de origem. O nome da
# imagem é o que se informa em "Imagem de VM Windows" no cadastro do produto.
#
#   ./salvar-imagem.sh <instância> <imagem-nova>
#
# Antes de salvar, dentro do Windows: se a imagem vai servir ao Praxis e ainda não foi
# preparada (ou o preparo mudou), execute \\host.lan\Data\prepare-runner.cmd como
# administrador. A instância continua existindo depois de salva.
source "$(dirname "${BASH_SOURCE[0]}")/comum.sh"

case "${1:-}" in -h|--help|--ajuda) sed -n '2,10p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;; esac
[ $# = 2 ] || erro "uso: ./salvar-imagem.sh <instância> <imagem-nova>"
NOME=$1 NOVA=$2
nome_valido "$NOME"; nome_valido "$NOVA"
exige_docker
pastas

INST="$INSTANCIAS/$NOME"
DEST="$IMAGENS/$NOVA"
[ -f "$INST/storage/data.qcow2" ] || erro "a instância '$NOME' não existe ou não tem disco em $INSTANCIAS."
[ ! -e "$DEST" ] || erro "a imagem '$NOVA' já existe em $IMAGENS. Escolha outro nome."

if [ "$(estado "win-$NOME")" = running ]; then
  passo "Desligando win-$NOME para copiar o disco (o Windows pode levar até 2 min)..."
  docker stop -t 120 "win-$NOME" >/dev/null
fi

passo "Gravando a imagem '$NOVA' (disco único, compactado; pode demorar)..."
mkdir -p "$DEST/storage"
falha() { apaga_pasta "$DEST"; erro "$1 A imagem incompleta foi removida."; }
cp "$INST"/storage/windows.* "$DEST/storage/" || falha "Falha ao copiar os arquivos da VM."
qemu_img "$INST/storage:/src:ro" "$DEST/storage:/dst" -- convert -p -c -O qcow2 /src/data.qcow2 /dst/data.qcow2 || falha "Falha ao converter o disco."
qemu_img "$DEST/storage:/dst:ro" -- check -q /dst/data.qcow2 || falha "O disco gravado não passou na conferência."

cp "$INST/template.env" "$DEST/template.env"
printf 'ORIGEM=%s (instancia %s)\nCRIADA=%s\n' "$(valor "$INST/instance.env" IMAGEM)" "$NOME" "$(date '+%Y-%m-%d %H:%M')" > "$DEST/image.env"

passo "Imagem '$NOVA' salva em $DEST ($(tamanho "$DEST"))."
echo "  No cadastro do produto, em \"Imagem de VM Windows\": $NOVA"
echo "  Para levar a outro servidor:  ./empacotar-imagem.sh $NOVA"
echo "  A instância continua existindo. Para apagá-la:  ./abrir-imagem.sh --remover $NOME"
