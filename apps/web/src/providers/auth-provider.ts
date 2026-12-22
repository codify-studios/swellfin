import type { AuthProvider } from "@refinedev/core";

import { auth, type LoginInput } from "@/lib/auth";
import { realtime } from "@/lib/realtime";

export const authProvider: AuthProvider = {
  login: async ({ email, password }: LoginInput) => {
    try {
      await auth.login({
        email,
        password,
      });

      return {
        success: true,
        redirectTo: "/",
      };
    } catch (error) {
      return {
        success: false,
        error: error instanceof Error ? error : new Error("Login failed."),
      };
    }
  },

  logout: async () => {
    try {
      await auth.logout();

      realtime.disconnect();

      return {
        success: true,
        redirectTo: "/login",
      };
    } catch (error) {
      return {
        success: false,
        error: error instanceof Error ? error : new Error("Logout failed."),
      };
    }
  },

  check: async () => {
    try {
      await auth.me();

      return {
        authenticated: true,
      };
    } catch {
      realtime.disconnect();

      return {
        authenticated: false,
        redirectTo: "/login",
      };
    }
  },

  getIdentity: () => auth.me(),

  onError: async (error) => {
    if (error?.statusCode === 401) {
      realtime.disconnect();

      return {
        logout: true,
        redirectTo: "/login",
        error,
      };
    }

    return {
      error,
    };
  },
};
