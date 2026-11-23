#!/usr/bin/env bash
# Instala na pasta de imagens um pacote .zip de imagem de VM Windows (gerado por
# empacotar-imagem.sh). Confere o SHA-256 quando o arquivo <pacote>.sha256 está ao lado.
#
#   ./instalar-imagem.sh /caminho/delphi12-v3.zip
source "$(dirname "${BASH_SOURCE[0]}")/comum.sh"

case "${1:-}" in -h|--help|--ajuda) sed -n '2,5p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;; esac
[ $# = 1 ] || erro "uso: ./instalar-imagem.sh <pacote.zip>"
ZIP=$1
[ -f "$ZIP" ] || erro "arquivo não encontrado: $ZIP"
command -v unzip >/dev/null 2>&1 || erro "unzip não encontrado (sudo apt-get install unzip)."
exige_docker
pastas

if [ -f "$ZIP.sha256" ]; then
  passo "Conferindo o SHA-256 (alguns minutos em pacotes grandes)..."
  esperado=$(awk '{print $1; exit}' "$ZIP.sha256")
  obtido=$(sha256sum "$ZIP" | awk '{print $1}')
  [ "$esperado" = "$obtido" ] || erro "SHA-256 não confere: o pacote está corrompido ou incompleto. Copie de novo."
else
  echo "AVISO: sem $ZIP.sha256 ao lado; o pacote não foi conferido." >&2
fi

# O pacote tem uma única pasta, com o nome da imagem, e o disco em storage/data.qcow2.
NOME=$(unzip -Z1 "$ZIP" | awk -F/ 'NF > 1 {print $1}' | sort -u)
[ -n "$NOME" ] && [ "$(echo "$NOME" | wc -l)" = 1 ] || erro "pacote fora do formato: esperava uma única pasta com o nome da imagem."
nome_valido "$NOME"
unzip -Z1 "$ZIP" | grep -qx "$NOME/storage/data.qcow2" || erro "pacote fora do formato: falta $NOME/storage/data.qcow2."
if unzip -Z1 "$ZIP" | grep -q '\.\./'; then erro "pacote com caminho inválido."; fi
DEST="$IMAGENS/$NOME"
[ ! -e "$DEST" ] || erro "a imagem '$NOME' já existe em $IMAGENS."

passo "Extraindo a imagem '$NOME' para $IMAGENS..."
unzip -q "$ZIP" -d "$IMAGENS" || { apaga_pasta "$DEST"; erro "falha ao extrair. A imagem incompleta foi removida."; }

apoio=$(qemu_img -- info "/images/$NOME/storage/data.qcow2" | sed -n 's/^backing file: //p')
if [ -n "$apoio" ]; then
  echo "AVISO: esta imagem é uma sobreposição e depende de $apoio; instale também a imagem de apoio." >&2
fi

passo "Imagem '$NOME' instalada ($(tamanho "$DEST"))."
echo "  No cadastro do produto, em \"Imagem de VM Windows\": $NOME"
echo "  Para instalar mais coisas nela:  ./abrir-imagem.sh $NOME <instância>"
