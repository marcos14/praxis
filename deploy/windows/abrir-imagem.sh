#!/usr/bin/env bash
# Abre uma imagem pronta de VM Windows para uma pessoa acessar e instalar o que faltar
# (software grande ou que depende de licença). O resultado vira imagem nova com
# salvar-imagem.sh. A instância é um disco de sobreposição sobre a imagem: abre na hora e
# ocupa só o que for gravado; a imagem de origem não é alterada e precisa continuar na
# pasta enquanto a instância existir.
#
#   ./abrir-imagem.sh <imagem> <instância> [--rede] [--web PORTA] [--rdp PORTA]
#   ./abrir-imagem.sh <instância>            liga de novo uma instância que já existe
#   ./abrir-imagem.sh --listar               imagens e instâncias
#   ./abrir-imagem.sh --parar <instância>    desliga o Windows (o disco fica)
#   ./abrir-imagem.sh --remover <instância>  apaga a instância e tudo o que foi feito nela
#
#   --rede  publica a tela e o RDP em todas as interfaces do servidor. Sem ela, só em
#           127.0.0.1, para acesso por túnel SSH. A tela pelo navegador não pede senha.
#
# Dentro do Windows, a pasta do servidor deploy/windows/shared aparece como \\host.lan\Data.
source "$(dirname "${BASH_SOURCE[0]}")/comum.sh"

ajuda() { sed -n '2,17p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; }
ACAO=abrir BIND=127.0.0.1 WEB='' RDP=''
ARGS=()
while [ $# -gt 0 ]; do
  case "$1" in
    --listar) ACAO=listar; shift ;;
    --parar) ACAO=parar; shift ;;
    --remover) ACAO=remover; shift ;;
    --rede) BIND=0.0.0.0; shift ;;
    --web) WEB=${2:?informe a porta}; shift 2 ;;
    --rdp) RDP=${2:?informe a porta}; shift 2 ;;
    -h|--help|--ajuda) ajuda; exit 0 ;;
    -*) echo "Opção desconhecida: $1 (use --ajuda)" >&2; exit 2 ;;
    *) ARGS+=("$1"); shift ;;
  esac
done

exige_docker
pastas

listar() {
  echo "Imagens prontas em ${IMAGENS}:"
  local d n
  for d in "$IMAGENS"/*/; do
    [ -f "${d}storage/data.qcow2" ] || continue
    n=$(basename "$d")
    printf '  %-22s %6s  criada: %s\n' "$n" "$(tamanho "$d")" "$(valor "${d}image.env" CRIADA)"
  done
  echo
  echo "Instâncias em ${INSTANCIAS}:"
  for d in "$INSTANCIAS"/*/; do
    [ -f "${d}instance.env" ] || continue
    n=$(basename "$d")
    printf '  %-22s imagem: %-18s tela: %-5s rdp: %-5s %s\n' "$n" "$(valor "${d}instance.env" IMAGEM)" \
      "$(valor "${d}instance.env" WEB_PORT)" "$(valor "${d}instance.env" RDP_PORT)" "$(estado "win-$n")"
  done
}

portas_usadas() {
  local f
  for f in "$INSTANCIAS"/*/instance.env; do
    [ -f "$f" ] || continue
    valor "$f" WEB_PORT; valor "$f" RDP_PORT
  done
  if command -v ss >/dev/null 2>&1; then ss -Hltn 2>/dev/null | awk '{print $4}' | sed 's/.*://'; fi
}
porta_livre() { # primeira porta livre a partir da informada
  local p=$1 usadas
  usadas=$(portas_usadas)
  while echo "$usadas" | grep -qx "$p"; do p=$((p + 1)); done
  echo "$p"
}

case "$ACAO" in
  listar) listar; exit 0 ;;
  parar)
    [ ${#ARGS[@]} = 1 ] || erro "uso: ./abrir-imagem.sh --parar <instância>"
    nome_valido "${ARGS[0]}"
    passo "Desligando win-${ARGS[0]} (o Windows pode levar até 2 min)..."
    docker stop -t 120 "win-${ARGS[0]}" >/dev/null
    exit 0 ;;
  remover)
    [ ${#ARGS[@]} = 1 ] || erro "uso: ./abrir-imagem.sh --remover <instância>"
    nome_valido "${ARGS[0]}"
    [ -d "$INSTANCIAS/${ARGS[0]}" ] || erro "a instância '${ARGS[0]}' não existe em $INSTANCIAS."
    passo "Removendo a instância ${ARGS[0]}..."
    docker rm -f "win-${ARGS[0]}" >/dev/null 2>&1 || true
    docker network rm "win-${ARGS[0]//./-}_default" >/dev/null 2>&1 || true
    apaga_pasta "$INSTANCIAS/${ARGS[0]}"
    exit 0 ;;
esac

case ${#ARGS[@]} in
  1) IMAGEM='' NOME=${ARGS[0]} ;;
  2) IMAGEM=${ARGS[0]} NOME=${ARGS[1]} ;;
  *) ajuda; exit 2 ;;
esac
nome_valido "$NOME"
INST="$INSTANCIAS/$NOME"
ENVI="$INST/instance.env"

if [ -f "$ENVI" ]; then
  atual=$(valor "$ENVI" IMAGEM)
  if [ -n "$IMAGEM" ] && [ "$IMAGEM" != "$atual" ]; then
    erro "a instância '$NOME' já existe e veio da imagem '$atual'. Use outro nome, ou ./abrir-imagem.sh $NOME para ligá-la de novo."
  fi
  IMAGEM=$atual
  WEB=${WEB:-$(valor "$ENVI" WEB_PORT)}
  RDP=${RDP:-$(valor "$ENVI" RDP_PORT)}
else
  [ -n "$IMAGEM" ] || erro "a instância '$NOME' não existe. Para criar: ./abrir-imagem.sh <imagem> $NOME"
  nome_valido "$IMAGEM"
  IMG="$IMAGENS/$IMAGEM"
  [ -f "$IMG/storage/data.qcow2" ] || erro "imagem '$IMAGEM' não encontrada em $IMAGENS (./abrir-imagem.sh --listar)."
  exige_kvm
  passo "Criando a instância '$NOME' sobre a imagem '$IMAGEM'..."
  mkdir -p "$INSTANCIAS" 2>/dev/null || erro "não foi possível criar $INSTANCIAS (defina PRAXIS_VM_INSTANCES_DIR ou prepare o servidor)."
  mkdir -p "$INST/storage" "$INST/oem"
  cp "$IMG"/storage/windows.* "$INST/storage/"
  # A VM tem de subir com a configuração com que o Windows foi instalado.
  if [ -f "$IMG/template.env" ]; then
    tr -d '\r' < "$IMG/template.env" | grep -E '^[A-Z][A-Z0-9_]*=[A-Za-z0-9._-]*$' > "$INST/template.env" || true
  else
    : > "$INST/template.env"
  fi
  if ! qemu_img "$INST/storage:/storage" -- create -q -f qcow2 -b "/images/$IMAGEM/storage/data.qcow2" -F qcow2 /storage/data.qcow2; then
    apaga_pasta "$INST"
    erro "não foi possível criar o disco da instância."
  fi
fi
WEB=${WEB:-$(porta_livre 8006)}
RDP=${RDP:-$(porta_livre 3389)}
printf 'IMAGEM=%s\nWEB_PORT=%s\nRDP_PORT=%s\nVM_BIND=%s\n' "$IMAGEM" "$WEB" "$RDP" "$BIND" > "$ENVI"

exige_kvm
# O preparo de runner fica ao alcance da VM em \\host.lan\Data (prepare-runner.cmd e o
# agente de sessão que ele instala).
mkdir -p "$AQUI/shared"
cp "$AQUI"/runner/*.cmd "$AQUI/shared/"

passo "Subindo win-$NOME..."
INSTANCE="$NOME" STORAGE_DIR="$INST/storage" OEM_DIR="$INST/oem" IMAGES_DIR="$IMAGENS" \
  docker compose --env-file "$INST/template.env" --env-file "$ENVI" -f "$AQUI/docker-compose.yml" -p "win-${NOME//./-}" up -d

usuario=$(valor "$INST/template.env" WIN_USER); usuario=${usuario:-Docker}
echo
echo "  Instância: $NOME (container win-$NOME), imagem de origem: $IMAGEM"
if [ "$BIND" = 127.0.0.1 ]; then
  echo "  Tela:      http://localhost:$WEB   (só neste servidor)"
  echo "  RDP:       localhost:$RDP   usuário: $usuario"
  echo "  Do seu computador, abra um túnel e use os mesmos endereços:"
  echo "    ssh -L $WEB:127.0.0.1:$WEB -L $RDP:127.0.0.1:$RDP USUARIO@SERVIDOR"
else
  ip=$(hostname -I 2>/dev/null | awk '{print $1}')
  echo "  Tela:      http://${ip:-SERVIDOR}:$WEB   (sem senha: qualquer um na rede controla a VM)"
  echo "  RDP:       ${ip:-SERVIDOR}:$RDP   usuário: $usuario"
fi
echo "  O Windows leva de 1 a 2 minutos para aparecer. Log: docker logs -f win-$NOME"
echo
echo "  Ao terminar as instalações:  ./salvar-imagem.sh $NOME <nome-da-imagem-nova>"
echo "  Para desistir:               ./abrir-imagem.sh --remover $NOME"
