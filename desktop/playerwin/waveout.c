// waveOut 输出（004 / M5）。只认识 PCM 缓冲与设备时钟，不认识解码器。
#include "waveout.h"

#include <windows.h>
#include <mmsystem.h>
#include <stdlib.h>
#include <string.h>

struct smwo {
	HWAVEOUT h;
	WAVEHDR *hdr;
	BYTE *mem;
	int n;
	int size;
	int free_count;
	int paused;
	uint64_t cont;
	uint32_t last_raw;
};

static void set_err(const wchar_t **err, const wchar_t *msg) {
	if (err) {
		*err = msg;
	}
}

int smwo_devices(void) { return (int)waveOutGetNumDevs(); }

int smwo_open(int buffers, int bytes_per_buffer, void **out, const wchar_t **err) {
	if (out == NULL) {
		return (int)MMSYSERR_INVALPARAM;
	}
	*out = NULL;
	if (buffers <= 0 || bytes_per_buffer <= 0) {
		set_err(err, L"音频缓冲参数非法");
		return (int)MMSYSERR_INVALPARAM;
	}
	WAVEFORMATEX wf;
	memset(&wf, 0, sizeof wf);
	wf.wFormatTag = WAVE_FORMAT_PCM;
	wf.nChannels = 2;
	wf.nSamplesPerSec = 48000;
	wf.wBitsPerSample = 16;
	wf.nBlockAlign = 4;
	wf.nAvgBytesPerSec = 192000;
	wf.cbSize = 0;

	struct smwo *s = (struct smwo *)calloc(1, sizeof *s);
	if (s == NULL) {
		set_err(err, L"内存不足，无法创建音频缓冲");
		return (int)MMSYSERR_NOMEM;
	}
	MMRESULT r = waveOutOpen(&s->h, WAVE_MAPPER, &wf, 0, 0, CALLBACK_NULL);
	if (r != MMSYSERR_NOERROR) {
		set_err(err, L"音频设备不可用，已改为静音播放");
		free(s);
		return (int)r;
	}
	s->n = buffers;
	s->size = bytes_per_buffer;
	s->hdr = (WAVEHDR *)calloc((size_t)buffers, sizeof(WAVEHDR));
	s->mem = (BYTE *)calloc((size_t)buffers, (size_t)bytes_per_buffer);
	if (s->hdr == NULL || s->mem == NULL) {
		set_err(err, L"内存不足，无法创建音频缓冲");
		waveOutClose(s->h);
		free(s->hdr);
		free(s->mem);
		free(s);
		return (int)MMSYSERR_NOMEM;
	}
	for (int i = 0; i < buffers; i++) {
		s->hdr[i].lpData = (LPSTR)(s->mem + (size_t)i * (size_t)bytes_per_buffer);
		s->hdr[i].dwBufferLength = (DWORD)bytes_per_buffer;
		r = waveOutPrepareHeader(s->h, &s->hdr[i], sizeof(WAVEHDR));
		if (r != MMSYSERR_NOERROR) {
			set_err(err, L"音频缓冲准备失败，已改为静音播放");
			for (int j = 0; j < i; j++) {
				waveOutUnprepareHeader(s->h, &s->hdr[j], sizeof(WAVEHDR));
			}
			waveOutClose(s->h);
			free(s->hdr);
			free(s->mem);
			free(s);
			return (int)r;
		}
	}
	s->free_count = buffers;
	*out = s;
	return 0;
}

void smwo_close(void *h) {
	struct smwo *s = (struct smwo *)h;
	if (s == NULL) {
		return;
	}
	if (s->h) {
		waveOutReset(s->h);
		for (int i = 0; i < s->n; i++) {
			waveOutUnprepareHeader(s->h, &s->hdr[i], sizeof(WAVEHDR));
		}
		waveOutClose(s->h);
	}
	free(s->hdr);
	free(s->mem);
	free(s);
}

int smwo_acquire(void *h, unsigned char **buf, int *index) {
	struct smwo *s = (struct smwo *)h;
	if (s == NULL || s->free_count <= 0) {
		return 0;
	}
	for (int i = 0; i < s->n; i++) {
		if ((s->hdr[i].dwFlags & WHDR_INQUEUE) == 0) {
			// 上一轮已播完的缓冲：DONE 位留着，waveOutWrite 会清掉。
			if (buf) {
				*buf = (unsigned char *)s->hdr[i].lpData;
			}
			if (index) {
				*index = i;
			}
			return 1;
		}
	}
	s->free_count = 0;
	return 0;
}

int smwo_submit(void *h, int index, int bytes) {
	struct smwo *s = (struct smwo *)h;
	if (s == NULL || index < 0 || index >= s->n || bytes != s->size) {
		return (int)MMSYSERR_INVALPARAM;
	}
	s->hdr[index].dwBufferLength = (DWORD)bytes;
	MMRESULT r = waveOutWrite(s->h, &s->hdr[index], sizeof(WAVEHDR));
	if (r != MMSYSERR_NOERROR) {
		return (int)r;
	}
	if (s->free_count > 0) {
		s->free_count--;
	}
	return 0;
}

int smwo_poll(void *h) {
	struct smwo *s = (struct smwo *)h;
	if (s == NULL) {
		return 0;
	}
	int free_now = 0;
	for (int i = 0; i < s->n; i++) {
		if ((s->hdr[i].dwFlags & WHDR_INQUEUE) == 0) {
			free_now++;
		}
	}
	s->free_count = free_now;
	return free_now;
}

int smwo_position(void *h, uint64_t *bytes) {
	struct smwo *s = (struct smwo *)h;
	if (s == NULL || bytes == NULL) {
		return (int)MMSYSERR_INVALPARAM;
	}
	MMTIME mt;
	memset(&mt, 0, sizeof mt);
	mt.wType = TIME_BYTES;
	MMRESULT r = waveOutGetPosition(s->h, &mt, sizeof mt);
	if (r != MMSYSERR_NOERROR) {
		return (int)r;
	}
	uint32_t raw = (uint32_t)mt.u.cb;
	if (raw < s->last_raw) {
		s->cont += (uint64_t)1 << 32;
	}
	s->last_raw = raw;
	*bytes = s->cont + raw;
	return 0;
}

int smwo_pause(void *h) {
	struct smwo *s = (struct smwo *)h;
	if (s == NULL) {
		return (int)MMSYSERR_INVALHANDLE;
	}
	s->paused = 1;
	return (int)waveOutPause(s->h);
}

int smwo_restart(void *h) {
	struct smwo *s = (struct smwo *)h;
	if (s == NULL) {
		return (int)MMSYSERR_INVALHANDLE;
	}
	s->paused = 0;
	return (int)waveOutRestart(s->h);
}

int smwo_reset(void *h) {
	struct smwo *s = (struct smwo *)h;
	if (s == NULL) {
		return (int)MMSYSERR_INVALHANDLE;
	}
	MMRESULT r = waveOutReset(s->h);
	if (r != MMSYSERR_NOERROR) {
		return (int)r;
	}
	for (int i = 0; i < s->n; i++) {
		waveOutUnprepareHeader(s->h, &s->hdr[i], sizeof(WAVEHDR));
		memset(&s->hdr[i], 0, sizeof(WAVEHDR));
		s->hdr[i].lpData = (LPSTR)(s->mem + (size_t)i * (size_t)s->size);
		s->hdr[i].dwBufferLength = (DWORD)s->size;
		waveOutPrepareHeader(s->h, &s->hdr[i], sizeof(WAVEHDR));
	}
	s->free_count = s->n;
	s->cont = 0;
	s->last_raw = 0;
	return 0;
}
