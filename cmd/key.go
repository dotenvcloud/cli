package cmd

import (
	"fmt"
	"text/tabwriter"

	"github.com/spf13/cobra"

	dotenv "github.com/dotenvcloud/sdk-go"

	"github.com/dotenvcloud/cli/internal/ui"
)

type keyRotateOptions struct {
	policy string
	force  bool
}

type keyReencryptOptions struct {
	oldKeys   []string
	clientKey string
}

func newKeyCmd() *cobra.Command {
	keyCmd := &cobra.Command{
		Use:   "key",
		Short: "Manage a project's encryption keys",
		Long:  `Inspect and manage the encryption keys for a project, including the key version history.`,
	}

	rotate := &keyRotateOptions{}
	reencrypt := &keyReencryptOptions{}

	keyHistoryCmd := &cobra.Command{
		Use:   "history <project>",
		Short: "List the encryption key version history for a project",
		Args:  cobra.ExactArgs(1),
		RunE:  runKeyHistory,
	}

	keyRotateCmd := &cobra.Command{
		Use:   "rotate <project>",
		Short: "Rotate a SERVER-managed encryption key",
		Long: `Rotate a server-managed encryption key. The server generates a new random key
and re-encrypts the current secrets.

--history-policy controls what happens to backup versions: 'keep' (default,
per the project setting) leaves them under the old key so they stay restorable
with it; 're_encrypt' moves them onto the new key (use after a key exposure).

Client-managed keys cannot be rotated from the CLI: rotation requires
re-encrypting every secret client-side against secret IDs the public API does
not expose. Use the web dashboard's rotation flow instead.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runKeyRotate(cmd, rotate, args)
		},
	}
	keyRotateCmd.Flags().StringVar(&rotate.policy, "history-policy", rotate.policy,
		"what happens to backup versions: keep | re_encrypt (default: project setting)")
	keyRotateCmd.Flags().BoolVarP(&rotate.force, "force", "f", rotate.force, "skip the confirmation prompt")

	keyReencryptCmd := &cobra.Command{
		Use:   "re-encrypt-history <project>",
		Short: "Re-encrypt historical backup versions onto the current client-managed key",
		Long: `Move backup versions still encrypted under OLD client-managed keys onto the
project's current key. Versions are decrypted locally with the old key(s) and
re-encrypted locally with the current key — plaintext never leaves this machine.

Old keys are supplied with --old-key (key file, repeatable) or entered at
the prompt; each is verified against its stored proof before use. The loop is
resumable: re-run the command to continue where it stopped.

Server-managed projects do not need this command — the server re-encrypts
history itself when a rotation runs with --history-policy=re_encrypt.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runKeyReencryptHistory(cmd, reencrypt, args)
		},
	}
	keyReencryptCmd.Flags().StringArrayVar(&reencrypt.oldKeys, "old-key", reencrypt.oldKeys, "old encryption key file (repeatable)")
	keyReencryptCmd.Flags().StringVar(&reencrypt.clientKey, "client-key", reencrypt.clientKey,
		"path to the CURRENT client encryption key file")

	keyCmd.AddCommand(keyHistoryCmd, keyRotateCmd, keyReencryptCmd)
	return keyCmd
}

func runKeyHistory(cmd *cobra.Command, args []string) error {
	printActiveIdentity()

	project := args[0]

	client, err := getAPIClient()
	if err != nil {
		return err
	}

	keys, resp, err := client.Encryption.GetKeyHistory(cmd.Context(), project)
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return versionsNotFoundHint(err)
	}

	if len(keys) == 0 {
		ui.PrintInfof("No encryption keys found for %s", project)
		return nil
	}

	w := tabwriter.NewWriter(ui.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "VERSION\tMANAGED\tACTIVE\tCREATED\tROTATED")
	fmt.Fprintln(w, "───────\t───────\t──────\t───────\t───────")
	for _, k := range keys {
		active := ""
		if k.IsActive {
			active = "✓"
		}
		rotated := k.RotatedAt
		if rotated == "" {
			rotated = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", k.Version, k.Managed, active, k.CreatedAt, rotated)
	}
	w.Flush()

	return nil
}

func runKeyRotate(cmd *cobra.Command, opts *keyRotateOptions, args []string) error {
	printActiveIdentity()

	project := args[0]

	if opts.policy != "" && opts.policy != policyKeep && opts.policy != policyReencrypt {
		return fmt.Errorf("invalid --history-policy %q: use keep or re_encrypt", opts.policy)
	}

	client, err := getAPIClient()
	if err != nil {
		return err
	}

	clientManaged, err := projectIsClientManaged(cmd.Context(), client, project)
	if err != nil {
		return err
	}
	if clientManaged {
		return fmt.Errorf(
			"project %q uses CLIENT-managed encryption; rotation re-encrypts every secret "+
				"client-side against secret IDs the public API does not expose, so it must be "+
				"done from the web dashboard's rotation flow", project,
		)
	}

	if !opts.force {
		warning := fmt.Sprintf("Rotate the encryption key for %q? The server generates a new key and re-encrypts the current secrets.", project)
		if opts.policy == policyReencrypt {
			warning += " Backup versions will also be re-encrypted — recovering them with the OLD key will no longer be possible."
		}
		confirmed, confirmErr := ui.Confirm(warning, false)
		if confirmErr != nil {
			return confirmErr
		}
		if !confirmed {
			ui.PrintInfof("Rotation canceled")
			return nil
		}
	}

	var rotateOpts *dotenv.RotateOptions
	if opts.policy != "" {
		rotateOpts = &dotenv.RotateOptions{HistoryPolicy: opts.policy}
	}

	newKey, resp, err := client.Encryption.RotateEncryptionKey(cmd.Context(), project, rotateOpts)
	if resp != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return HandleAPIError(err)
	}

	ui.PrintSuccessf("Encryption key rotated; the active key is now v%d", newKey.Version)
	return nil
}

// reencryptVersion decrypts one historical blob with its old key and re-encrypts
// it under the current data key. Returns (cipher, true, nil) on success,
// ("", false, nil) when it cannot be decrypted with the supplied key (the caller
// should skip it), or an error for unrecoverable failures. Plaintext stays local.
func reencryptVersion(
	content, oldKeyValue string,
	current *projectCipher,
	hist *dotenv.EncryptionKeyVersion,
) (cipher string, decrypted bool, err error) {
	plaintext, derr := decryptUnderOldKey(content, oldKeyValue, hist)
	if derr != nil {
		return "", false, nil // undecryptable with the supplied key — caller skips
	}

	cipher, eerr := current.Encrypt(plaintext)
	if eerr != nil {
		return "", false, fmt.Errorf("failed to re-encrypt: %w", eerr)
	}
	return cipher, true, nil
}

// runKeyReencryptHistory walks the paginated list of backup versions still under
// old client-managed keys and re-encrypts each onto the current key locally. The
// per-version key resolution, salt/legacy decrypt paths and batch submission make
// it inherently branchy and long.
//
//nolint:gocyclo,funlen // inherently branchy paginated crypto orchestration
func runKeyReencryptHistory(cmd *cobra.Command, opts *keyReencryptOptions, args []string) error {
	printActiveIdentity()

	project := args[0]
	ctx := cmd.Context()

	client, err := getAPIClient()
	if err != nil {
		return err
	}

	keys := &keyResolver{
		client:        client,
		project:       project,
		clientKeyFlag: opts.clientKey,
		oldKeys:       opts.oldKeys,
		prompt:        promptForClientKey,
	}

	// Current key: client-managed projects resolve it locally; server-managed
	// projects don't need this command at all.
	clientManaged, err := keys.clientManaged(ctx)
	if err != nil {
		return err
	}
	if !clientManaged {
		return fmt.Errorf(
			"project %q is SERVER-managed; the server re-encrypts history itself — rotate "+
				"with 'dotenv key rotate %s --history-policy=re_encrypt' instead", project, project,
		)
	}

	current, err := keys.currentKey(ctx)
	if err != nil {
		return err
	}
	currentCipher, err := current.cipher()
	if err != nil {
		return err
	}
	currentProof, err := current.writeProof()
	if err != nil {
		return err
	}

	history, histResp, err := client.Encryption.GetKeyHistory(ctx, project)
	if histResp != nil {
		defer histResp.Body.Close()
	}
	if err != nil {
		return versionsNotFoundHint(err)
	}
	byVersion := map[string]*dotenv.EncryptionKeyVersion{}
	for _, k := range history {
		byVersion[k.Version] = k
	}

	totalUpdated := 0
	for {
		pending, remaining, resp, perr := client.Encryption.ListPendingReencrypt(ctx, project, 100)
		if resp != nil {
			resp.Body.Close()
		}
		if perr != nil {
			return versionsNotFoundHint(perr)
		}
		if len(pending) == 0 {
			break
		}

		batch := make([]dotenv.ReencryptedVersion, 0, len(pending))
		for _, p := range pending {
			oldKeyValue, kerr := keys.oldKey(p.KeyVersion, byVersion[p.KeyVersion], p.Content)
			if kerr != nil {
				return kerr
			}

			cipher, decrypted, rerr := reencryptVersion(p.Content, oldKeyValue, currentCipher, byVersion[p.KeyVersion])
			if rerr != nil {
				return fmt.Errorf("version %d (key v%s): %w", p.ID, p.KeyVersion, rerr)
			}
			if !decrypted {
				ui.PrintWarningf("version %d could not be decrypted with key v%s — skipping", p.ID, p.KeyVersion)
				continue
			}
			batch = append(batch, dotenv.ReencryptedVersion{ID: p.ID, Content: cipher})
		}

		if len(batch) == 0 {
			return fmt.Errorf(
				"%d version(s) remain but none could be decrypted with the supplied "+
					"keys; provide the right --old-key values", remaining,
			)
		}

		updated, left, subResp, serr := client.Encryption.SubmitReencryptedHistory(ctx, project, batch, currentProof)
		if subResp != nil {
			subResp.Body.Close()
		}
		if serr != nil {
			return HandleAPIError(serr)
		}

		totalUpdated += updated
		ui.PrintInfof("Re-encrypted %d version(s), %d remaining", totalUpdated, left)

		if left == 0 {
			break
		}
	}

	ui.PrintSuccessf("History re-encryption complete (%d version(s) updated)", totalUpdated)
	return nil
}
