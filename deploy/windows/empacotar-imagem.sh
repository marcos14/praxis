#!/usr/bin/env bash
# Empacota uma imagem pronta de VM Windows num .zip, com o SHA-256 ao lado, para levar a
# outro servidor (lá: instalar-imagem.sh). O disco já é compactado, então o zip só
# armazena: o ganho é ter um arquivo único e conferível.
#
#   ./empacotar-imagem.sh <imagem> [pasta-de-destino]     (padrão: a pasta atual)
source "$(dirname "${BASH_SOURCE[0]}")/comum.sh"

case "${1:-}" in -h|--help|--ajuda) sed -n '2,6p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;; esac
[ $# = 1 ] || [ $# = 2 ] || erro "uso: ./empacotar-imagem.sh <imagem> [pasta-de-destino]"
NOME=$1
SAIDA=$(cd "${2:-.}" 2>/dev/null && pwd) || erro "pasta de destino não encontrada: ${2:-.}"
nome_valido "$NOME"
command -v zip >/dev/null 2>&1 || erro "zip não encontrado (sudo apt-get install zip)."
exige_docker
pastas

[ -f "$IMAGENS/$NOME/storage/data.qcow2" ] || erro "imagem '$NOME' não encontrada em $IMAGENS."
apoio=$(qemu_img -- info "/images/$NOME/storage/data.qcow2" | sed -n 's/^backing file: //p')
[ -z "$apoio" ] || erro "a imagem '$NOME' é uma sobreposição sobre $apoio e não funciona sozinha. Abra-a (abrir-imagem.sh) e salve com outro nome (salvar-imagem.sh): o resultado é um disco único."
ZIP="$SAIDA/$NOME.zip"
[ ! -e "$ZIP" ] || erro "$ZIP já existe."

passo "Empacotando '$NOME' ($(tamanho "$IMAGENS/$NOME")) em $ZIP..."
(cd "$IMAGENS" && zip -0 -q -r "$ZIP" "$NOME") || { rm -f "$ZIP"; erro "falha ao gerar o zip."; }
(cd "$SAIDA" && sha256sum "$NOME.zip" > "$NOME.zip.sha256")

passo "Pacote pronto: $ZIP ($(tamanho "$ZIP"))"
echo "  Leve os dois arquivos ($NOME.zip e $NOME.zip.sha256) para o outro servidor e, lá:"
echo "    ./deploy/windows/instalar-imagem.sh /caminho/$NOME.zip"
