const BASE_URL = '/api/v1';

interface ApiError {
	code: string;
	message: string;
}

interface ApiResponse<T> {
	data?: T;
	error?: ApiError;
}

async function request<T>(
	method: string,
	path: string,
	body?: Record<string, unknown>
): Promise<ApiResponse<T>> {
	const headers: Record<string, string> = {
		'Content-Type': 'application/json'
	};

	// Attach auth token if available
	const token = localStorage.getItem('razad_token');
	if (token) {
		headers['Authorization'] = `Bearer ${token}`;
	}

	try {
		const res = await fetch(`${BASE_URL}${path}`, {
			method,
			headers,
			body: body ? JSON.stringify(body) : undefined
		});

		const json = res.status === 204 ? null : await res.json();

		if (!res.ok) {
			return { error: json?.error ?? { code: 'unknown', message: res.statusText } };
		}

		return { data: json };
	} catch (err) {
		return {
			error: {
				code: 'network_error',
				message: err instanceof Error ? err.message : 'Network error'
			}
		};
	}
}

// unduh mengambil berkas biner dengan header Authorization yang sama; <a href>
// biasa tidak membawa token sehingga endpoint terlindungi akan menjawab 401.
export async function unduhBerkas(
	path: string
): Promise<{ blob?: Blob; filename?: string; error?: ApiError }> {
	const headers: Record<string, string> = {};
	const token = localStorage.getItem('razad_token');
	if (token) headers['Authorization'] = `Bearer ${token}`;

	try {
		const res = await fetch(`${BASE_URL}${path}`, { headers });
		if (!res.ok) {
			let json: { error?: ApiError } | null = null;
			try {
				json = await res.json();
			} catch {
				json = null;
			}
			return { error: json?.error ?? { code: 'unknown', message: res.statusText } };
		}
		const disposisi = res.headers.get('Content-Disposition') ?? '';
		const cocok = /filename="?([^";]+)"?/.exec(disposisi);
		return { blob: await res.blob(), filename: cocok?.[1] };
	} catch (err) {
		return {
			error: {
				code: 'network_error',
				message: err instanceof Error ? err.message : 'Network error'
			}
		};
	}
}

export const api = {
	get: <T>(path: string) => request<T>('GET', path),
	post: <T>(path: string, body?: Record<string, unknown>) => request<T>('POST', path, body),
	put: <T>(path: string, body?: Record<string, unknown>) => request<T>('PUT', path, body),
	patch: <T>(path: string, body?: Record<string, unknown>) => request<T>('PATCH', path, body),
	delete: <T>(path: string) => request<T>('DELETE', path)
};
