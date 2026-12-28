"""Run in a separate venv with polymarket-client==0.24.0 and eth-account==0.13.7."""

import json
from importlib.metadata import version
from pathlib import Path

from eth_account import Account
from eth_account.messages import encode_typed_data
from polymarket._internal.actions.orders.typed_data import (
    build_order_signature,
    build_order_typed_data,
)
from polymarket._internal.actions.orders.types import BYTES32_ZERO, UnsignedOrder
from polymarket._internal.actions.relayer.calls import TransactionCall
from polymarket._internal.actions.relayer.signing.deposit_wallet import sign_deposit_wallet_batch
from polymarket._internal.wallet import wrap_deposit_wallet_session_signer_signature


def main():
    signer = Account.from_key("0x" + "01" * 32)  # Synthetic test key.
    wallet = "0x" + "22" * 20
    result = {
        "sdk": "polymarket-client==" + version("polymarket-client"),
        "eth_account": version("eth-account"),
    }
    for kind in range(4):
        order = UnsignedOrder(
            chain_id=137,
            builder=BYTES32_ZERO,
            exchange_address="0xe3333700cA9d93003F00f0F71f8515005F6c00Aa",
            expiration=0,
            maker=signer.address if kind == 0 else wallet,
            maker_amount=1000000,
            metadata=BYTES32_ZERO,
            order_type="GTC",
            salt=1,
            side="BUY",
            signature_type=kind,
            signer=wallet if kind == 3 else signer.address,
            taker_amount=500000,
            timestamp=1790000000000,
            token_id="1",
            protocol_version="3",
        )
        message = encode_typed_data(full_message=build_order_typed_data(order))
        signature = "0x" + signer.sign_message(message).signature.hex()
        result[f"order_{kind}"] = build_order_signature(order, signature)

    result["session_order"] = wrap_deposit_wallet_session_signer_signature(
        signer.address, result["order_3"]
    )
    result["batch"] = sign_deposit_wallet_batch(
        signer,
        wallet=wallet,
        calls=[
            TransactionCall(to="0x" + "33" * 20, data="0xdeadbeef"),
            TransactionCall(to="0x" + "44" * 20, data="0x01020304"),
        ],
        nonce="42",
        deadline="1800000000",
        chain_id=137,
    )
    result["session_batch"] = wrap_deposit_wallet_session_signer_signature(
        signer.address, result["batch"]
    )
    root = Path(__file__).resolve().parents[2]
    target = root / "testdata/golden/polymarket-client/protocol_v2.json"
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
