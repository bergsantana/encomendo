package portal

import (
	"strings"
	"testing"
)

func TestParsePixKey(t *testing.T) {
	t.Parallel()

	const uuid = "0190b5f2-7a3c-7d11-8b2e-4c5d6e7f8091"
	tests := []struct {
		name     string
		kind     PixKind
		value    string
		receiver string
		want     PixKey
		field    string // "" when the key is valid
		message  string
	}{
		{name: "cpf with punctuation", kind: PixCPF, value: "529.982.247-25", want: PixKey{PixCPF, "52998224725", ""}},
		{name: "cpf digits and spaces around", kind: PixCPF, value: " 52998224725 ", want: PixKey{PixCPF, "52998224725", ""}},
		{name: "cpf wrong check digit", kind: PixCPF, value: "529.982.247-24", field: "pix.key", message: "Confira o CPF."},
		{name: "cpf first check digit wrong", kind: PixCPF, value: "52998224735", field: "pix.key", message: "Confira o CPF."},
		{name: "cpf repeated digits", kind: PixCPF, value: "111.111.111-11", field: "pix.key", message: "Confira o CPF."},
		{name: "cpf too short", kind: PixCPF, value: "5299822472", field: "pix.key", message: "Confira o CPF."},
		{name: "cpf with letters", kind: PixCPF, value: "529.982.247-2a", field: "pix.key", message: "Confira o CPF."},
		{name: "cpf is not a cnpj", kind: PixCPF, value: "11.222.333/0001-81", field: "pix.key", message: "Confira o CPF."},
		{name: "cnpj with punctuation", kind: PixCNPJ, value: "11.222.333/0001-81", want: PixKey{PixCNPJ, "11222333000181", ""}},
		{name: "cnpj digits", kind: PixCNPJ, value: "11222333000181", want: PixKey{PixCNPJ, "11222333000181", ""}},
		{name: "cnpj wrong check digit", kind: PixCNPJ, value: "11.222.333/0001-82", field: "pix.key", message: "Confira o CNPJ."},
		{name: "cnpj first check digit wrong", kind: PixCNPJ, value: "11222333000191", field: "pix.key", message: "Confira o CNPJ."},
		{name: "cnpj repeated digits", kind: PixCNPJ, value: "00000000000000", field: "pix.key", message: "Confira o CNPJ."},
		{name: "cnpj is not a cpf", kind: PixCNPJ, value: "52998224725", field: "pix.key", message: "Confira o CNPJ."},
		// The Receita Federal's own example of an alphanumeric CNPJ (IN RFB 2229/2024).
		{name: "alphanumeric cnpj", kind: PixCNPJ, value: "12.ABC.345/01DE-35", want: PixKey{PixCNPJ, "12ABC34501DE35", ""}},
		{name: "alphanumeric cnpj in lower case", kind: PixCNPJ, value: "12abc34501de35", want: PixKey{PixCNPJ, "12ABC34501DE35", ""}},
		{name: "alphanumeric cnpj wrong check digit", kind: PixCNPJ, value: "12ABC34501DE36", field: "pix.key", message: "Confira o CNPJ."},
		{name: "cnpj with a letter in a check digit", kind: PixCNPJ, value: "12ABC34501DE3A", field: "pix.key", message: "Confira o CNPJ."},
		{name: "cpf with a letter", kind: PixCPF, value: "5299822472A", field: "pix.key", message: "Confira o CPF."},
		{name: "email lower-cased", kind: PixEmail, value: " Maria@Loja.COM.br ", want: PixKey{PixEmail, "maria@loja.com.br", ""}},
		{name: "email without domain dot", kind: PixEmail, value: "maria@loja", field: "pix.key", message: "Confira o e-mail."},
		{name: "email with trailing dot", kind: PixEmail, value: "maria@loja.", field: "pix.key", message: "Confira o e-mail."},
		{name: "email with a name", kind: PixEmail, value: "Maria <maria@loja.com>", field: "pix.key", message: "Confira o e-mail."},
		{name: "email with a comment", kind: PixEmail, value: "maria(x)@loja.com", field: "pix.key", message: "Confira o e-mail."},
		{name: "email with a space", kind: PixEmail, value: "ma ria@loja.com", field: "pix.key", message: "Confira o e-mail."},
		{name: "email empty", kind: PixEmail, value: "x", field: "pix.key", message: "Confira o e-mail."},
		{name: "email too long", kind: PixEmail, value: strings.Repeat("a", 70) + "@loja.com", field: "pix.key", message: "Confira o e-mail."},
		{name: "phone mobile with mask", kind: PixPhone, value: "(11) 91234-5678", want: PixKey{PixPhone, "+5511912345678", ""}},
		{name: "phone mobile digits", kind: PixPhone, value: "11912345678", want: PixKey{PixPhone, "+5511912345678", ""}},
		{name: "phone with country code", kind: PixPhone, value: "+55 11 91234-5678", want: PixKey{PixPhone, "+5511912345678", ""}},
		{name: "phone with 55 and no plus", kind: PixPhone, value: "5511912345678", want: PixKey{PixPhone, "+5511912345678", ""}},
		{name: "phone landline", kind: PixPhone, value: "(11) 3456-7890", want: PixKey{PixPhone, "+551134567890", ""}},
		{name: "phone landline with 55", kind: PixPhone, value: "551134567890", want: PixKey{PixPhone, "+551134567890", ""}},
		{name: "phone with DDD 55", kind: PixPhone, value: "55912345678", want: PixKey{PixPhone, "+5555912345678", ""}},
		{name: "phone 9 digits not starting with 9", kind: PixPhone, value: "11812345678", field: "pix.key", message: "Confira o telefone: use DDD e 8 ou 9 dígitos."},
		{name: "phone without DDD", kind: PixPhone, value: "912345678", field: "pix.key", message: "Confira o telefone: use DDD e 8 ou 9 dígitos."},
		{name: "phone DDD with zero", kind: PixPhone, value: "01912345678", field: "pix.key", message: "Confira o telefone: use DDD e 8 ou 9 dígitos."},
		{name: "phone second DDD digit zero", kind: PixPhone, value: "10912345678", field: "pix.key", message: "Confira o telefone: use DDD e 8 ou 9 dígitos."},
		{name: "phone plus without 55", kind: PixPhone, value: "+11912345678", field: "pix.key", message: "Confira o telefone: use DDD e 8 ou 9 dígitos."},
		{name: "phone long without 55", kind: PixPhone, value: "4411912345678", field: "pix.key", message: "Confira o telefone: use DDD e 8 ou 9 dígitos."},
		{name: "phone with letters", kind: PixPhone, value: "11 9123x-5678", field: "pix.key", message: "Confira o telefone: use DDD e 8 ou 9 dígitos."},
		{name: "phone too long", kind: PixPhone, value: "+55119123456789", field: "pix.key", message: "Confira o telefone: use DDD e 8 ou 9 dígitos."},
		{name: "random lower-cased", kind: PixRandom, value: strings.ToUpper(uuid), want: PixKey{PixRandom, uuid, ""}},
		{name: "random not a uuid", kind: PixRandom, value: "0190b5f2", field: "pix.key", message: "Confira a chave aleatória."},
		{name: "random nil uuid", kind: PixRandom, value: "00000000-0000-0000-0000-000000000000", field: "pix.key", message: "Confira a chave aleatória."},
		{name: "receiver trimmed", kind: PixCPF, value: "52998224725", receiver: "  Maria da Loja ", want: PixKey{PixCPF, "52998224725", "Maria da Loja"}},
		{name: "receiver of 60", kind: PixCPF, value: "52998224725", receiver: strings.Repeat("ã", 60), want: PixKey{PixCPF, "52998224725", strings.Repeat("ã", 60)}},
		{name: "receiver of 61", kind: PixCPF, value: "52998224725", receiver: strings.Repeat("ã", 61), field: "pix.receiver", message: "Use um nome de até 60 caracteres."},
		{name: "receiver with a line break", kind: PixCPF, value: "52998224725", receiver: "Maria\nLoja", field: "pix.receiver", message: "Use um nome de até 60 caracteres."},
		{name: "unknown kind", kind: "boleto", value: "123", field: "pix.kind", message: "Escolha o tipo da chave."},
		{name: "value without kind", kind: "", value: "123", field: "pix.kind", message: "Escolha o tipo da chave."},
		{name: "kind without value", kind: PixCPF, value: "  ", field: "pix.key", message: "Confira o CPF."},
		{name: "no key", kind: "", value: "", want: PixKey{}},
		{name: "receiver without key", kind: "", value: "", receiver: "Maria", field: "pix.kind", message: "Escolha o tipo da chave."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParsePixKey(string(tt.kind), tt.value, tt.receiver)
			if tt.field != "" {
				wantField(t, err, tt.field, tt.message)
				if got != (PixKey{}) {
					t.Errorf("key = %+v with an error, want the zero key", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParsePixKey: %v", err)
			}
			if got != tt.want {
				t.Errorf("key = %+v, want %+v", got, tt.want)
			}
			if got.Zero() != (tt.want == PixKey{}) {
				t.Errorf("Zero() = %v for %+v", got.Zero(), got)
			}
		})
	}
}

func TestParsePixKey_ListsEveryBadField(t *testing.T) {
	t.Parallel()

	_, err := ParsePixKey("cpf", "123", strings.Repeat("x", 61))
	got := fieldsOf(t, err)
	if len(got) != 2 || got["pix.key"] == "" || got["pix.receiver"] == "" {
		t.Errorf("fields = %v, want pix.key and pix.receiver", got)
	}
}

// A key that parses keeps parsing to itself: the stored form is its own
// normal form, whatever the input was.
func FuzzParsePixKey(f *testing.F) {
	for _, kind := range []string{"cpf", "cnpj", "email", "phone", "random", "", "x"} {
		f.Add(kind, "529.982.247-25", "Maria")
		f.Add(kind, "11.222.333/0001-81", "")
		f.Add(kind, "+55 (11) 91234-5678", "")
		f.Add(kind, "Maria@Loja.com", "")
		f.Add(kind, "0190B5F2-7A3C-7D11-8B2E-4C5D6E7F8091", "")
	}
	f.Fuzz(func(t *testing.T, kind, value, receiver string) {
		key, err := ParsePixKey(kind, value, receiver)
		if err != nil {
			if key != (PixKey{}) {
				t.Fatalf("key %+v with error %v", key, err)
			}
			return
		}
		again, err := ParsePixKey(string(key.Kind), key.Value, key.Receiver)
		if err != nil || again != key {
			t.Fatalf("not stable: %+v then %+v, %v", key, again, err)
		}
		if !key.Zero() && strings.ContainsAny(key.Value, " \t\n") {
			t.Fatalf("value %q has white space", key.Value)
		}
	})
}
