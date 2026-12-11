import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import {
	fetchSession,
	signIn,
	signOut,
	watchExpiredSession,
	type Session,
} from "../api";

const field =
	"w-full rounded border border-slate-300 px-2 py-1 text-sm text-slate-800";
const button =
	"rounded bg-slate-700 px-3 py-1 text-sm text-white disabled:opacity-40";

function message(err: unknown): string {
	return err instanceof Error ? err.message : String(err);
}

export interface SignInGateProps {
	/** Renders the app for the session; called only once one is known. */
	children: (session: Session, signOut: () => void) => ReactNode;
}

/**
 * Asks the server whether signing in is required and shows the sign-in form
 * until there is a session; on the local machine the server requires none
 * and the app shows at once. Only a 401 shows the form: when the question
 * fails otherwise, the app shows as if no sign-in were required, which
 * opens nothing because the server still refuses every unsigned request.
 *
 * When an API request is answered with 401 after signing in, the session
 * has ended and the form shows again over the app, which stays mounted
 * underneath, so that signing in returns the user to the view they were on.
 */
export function SignInGate({ children }: SignInGateProps) {
	const [session, setSession] = useState<Session | null>();
	const [expired, setExpired] = useState(false);
	const [signOutError, setSignOutError] = useState<string>();

	const signInRequired = session?.signInRequired === true;
	useEffect(() => {
		if (!signInRequired) return;
		return watchExpiredSession(() => setExpired(true));
	}, [signInRequired]);

	useEffect(() => {
		const ctl = new AbortController();
		fetchSession(ctl.signal)
			.then(setSession)
			.catch(() => {
				if (!ctl.signal.aborted) setSession({ signInRequired: false });
			});
		return () => ctl.abort();
	}, []);

	const leave = () => {
		setSignOutError(undefined);
		signOut()
			.then(() => setSession(null))
			.catch((err: unknown) => setSignOutError(`Not signed out: ${message(err)}`));
	};

	const renewed = (s: Session) => {
		setExpired(false);
		setSession(s);
	};

	if (session)
		return (
			<>
				<div inert={expired} aria-hidden={expired || undefined}>
					{signOutError && (
						<p role="alert" className="px-4 py-1 text-sm text-red-700">
							{signOutError}
						</p>
					)}
					{children(session, leave)}
				</div>
				{expired && (
					<div className="fixed inset-0 z-50 bg-slate-900/40">
						<SignInForm
							onSignedIn={renewed}
							notice="Your session has ended. Sign in again to go on where you were."
						/>
					</div>
				)}
			</>
		);
	if (session === null) return <SignInForm onSignedIn={setSession} />;
	return null;
}

function SignInForm({
	onSignedIn,
	notice,
}: {
	onSignedIn: (s: Session) => void;
	notice?: string;
}) {
	const [name, setName] = useState("");
	const [password, setPassword] = useState("");
	const [error, setError] = useState<string>();
	const [busy, setBusy] = useState(false);

	const submit = async (e: FormEvent) => {
		e.preventDefault();
		setBusy(true);
		setError(undefined);
		try {
			onSignedIn(await signIn(name, password));
		} catch (err) {
			setPassword("");
			setError(message(err));
		} finally {
			setBusy(false);
		}
	};

	return (
		<main
			className={`flex h-screen items-center justify-center ${notice ? "" : "bg-slate-50"}`}
		>
			<form
				onSubmit={submit}
				aria-label="Sign in"
				className="flex w-72 flex-col gap-3 rounded border border-slate-200 bg-white p-6 shadow-sm"
			>
				<h1 className="font-semibold text-slate-800">Sign in to netmap</h1>
				{notice && <p className="text-sm text-slate-700">{notice}</p>}
				<label className="text-sm text-slate-700">
					Name
					<input
						className={field}
						autoComplete="username"
						value={name}
						onChange={(e) => setName(e.target.value)}
						required
					/>
				</label>
				<label className="text-sm text-slate-700">
					Password
					<input
						className={field}
						type="password"
						autoComplete="current-password"
						value={password}
						onChange={(e) => setPassword(e.target.value)}
						required
					/>
				</label>
				{error && (
					<p role="alert" className="text-sm text-red-700">
						{error}
					</p>
				)}
				<button
					type="submit"
					className={button}
					disabled={busy || name === "" || password === ""}
				>
					Sign in
				</button>
			</form>
		</main>
	);
}
