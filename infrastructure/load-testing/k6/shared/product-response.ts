// Product response contract shared by read and update workloads.
export interface ProductBody {
  id: number;
  name: string;
  price: number;
  version: number;
  updated_at: string;
}

export function isProductResponse(body: unknown, requestedId: number): body is ProductBody {
  if (body === null || typeof body !== 'object' || Array.isArray(body)) return false;
  const value = body as Record<string, unknown>;
  return value.id === requestedId &&
    typeof value.name === 'string' && value.name.trim().length > 0 &&
    // The read seed includes an int64 max price that JSON.parse cannot represent
    // exactly. Update fixtures additionally require safe values before PUT.
    typeof value.price === 'number' && Number.isInteger(value.price) && value.price >= 0 &&
    typeof value.version === 'number' && Number.isSafeInteger(value.version) && value.version > 0 &&
    typeof value.updated_at === 'string' && Number.isFinite(Date.parse(value.updated_at));
}
