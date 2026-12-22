export type Identity = {
  id: string;
  email: string;
  displayName: string;
};

export type LoginInput = {
  email: string;
  password: string;
};

export class AuthError extends Error {
  readonly statusCode: number;

  constructor(statusCode: number, message: string) {
    super(message);

    this.name = "Authentication Error";
    this.statusCode = statusCode;
  }
}

let pendingIdentity: Promise<Identity> | undefined;

async function request(path: string, options?: RequestInit): Promise<Response> {
  const response = await fetch(`/api/auth${path}`, {
    ...options,
    credentials: "same-origin",
    cache: "no-store",
  });

  if (!response.ok) {
    if (response.status === 401) {
      throw new AuthError(401, "Invalid email, password or session.");
    }

    if (response.status === 429) {
      throw new AuthError(429, "Too many attempts. Please try again.");
    }

    throw new AuthError(response.status, "Authentication request failed.");
  }

  return response;
}

async function fetchIdentity(): Promise<Identity> {
  const response = await request("/me");

  return response.json();
}

function getIdentity(): Promise<Identity> {
  if (pendingIdentity) {
    return pendingIdentity;
  }

  const currentRequest: Promise<Identity> = fetchIdentity().finally(() => {
    if (pendingIdentity === currentRequest) {
      pendingIdentity = undefined;
    }
  });

  pendingIdentity = currentRequest;

  return currentRequest;
}

export const auth = {
  async login(input: LoginInput): Promise<Identity> {
    pendingIdentity = undefined;

    try {
      const response = await request("/login", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
        },
        body: JSON.stringify(input),
      });

      return await response.json();
    } finally {
      pendingIdentity = undefined;
    }
  },

  async logout(): Promise<void> {
    pendingIdentity = undefined;

    try {
      await request("/logout", {
        method: "POST",
      });
    } finally {
      pendingIdentity = undefined;
    }
  },

  me: getIdentity,
};
