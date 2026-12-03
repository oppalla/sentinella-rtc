# Origem do player

Base: `www/video-rtc.js`, go2rtc upstream v1.9.14, VideoRTC v1.6.0. Licença MIT preservada em `web/vendor/LICENSE-go2rtc.txt`.

A cópia em `web/vendor/video-rtc.js` acrescenta uma guarda marcada `viewer-sourcebuffer-guard`: o callback updateend ignora um SourceBuffer que já foi retirado do MediaSource ou já substituído por MediaStream WebRTC. ManagedMediaSource permanece aceito. Essa situação foi reproduzida na troca/encerramento do stream durante a negociação WebRTC/MSE.

As adaptações de sessão, seleção do modo e descarte de eventos antigos ficam na subclasse em `web/app.js`. Na0.3, a troca MSE→WebRTC atribui diretamente o MediaStream pronto, sem limpar antes a imagem; o blob antigo é liberado depois. Mantém o WebSocket autenticado para revogação no servidor. As versões0.1/0.2 e a cópia original do upstream não foram editadas.

A0.3 também substitui a limpeza herdada que atribuía src vazio ao vídeo: remove o atributo, descarrega a seleção anterior e fecha os recursos antes de abrir outra fonte. O erro de mídia pendente da limpeza anterior podia fechar o WebSocket novo e provocar a espera de reconexão de15segundos. A subclasse registra tentativas/primeiro playing apenas para diagnóstico local; não contém credenciais.

## Alteração local da 0.5 — 30/10/2026

O vídeo temporário usado para escolher WebRTC versus MSE passa a ser explicitamente muted, playsInline e autoplay, com play() tratado. Isso permite apresentar o primeiro frame em contexto móvel antes da seleção, sem emitir som ou abrir outra conexão. Demais regras locais de sessão, teardown e SourceBuffer continuam preservadas. A 0.4 e o motor go2rtc não foram alterados.
